// Package contracts writes the frozen client contract from the server's own code:
//
//   - openapi.yaml: every route the api serves, read from the router registrations
//     (mux.Handle / mux.HandleFunc), with who may call it (the auth wrapper), the request body (the
//     struct given to httpx.DecodeJSON), the answers (httpx.WriteJSON, WriteHeader), path, query and
//     header parameters, and whether it takes an Idempotency-Key;
//   - sdui_schema.json: the Studio screen format (docs, the 14 blocks, card variants, actions,
//     data refs, themes, the 16 palettes and the slot keys), reflected from package studio.
//
// Nothing is written by hand, so the contract cannot drift from the code: cmd/contracts writes the
// files and the package test fails when the committed files differ from a fresh run.
package contracts

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// modulePath is the Go module of the server.
const modulePath = "hyperlocall"

// pkg is one parsed package.
type pkg struct {
	path  string // import path
	name  string
	dir   string
	files []*ast.File
	// funcs holds functions and methods by name (methods of every receiver).
	funcs map[string][]*ast.FuncDecl
	// types holds the package's type declarations.
	types map[string]*ast.TypeSpec
	// values holds package-level const and var values with one expression each.
	values map[string]ast.Expr
	// marshalers are types with their own MarshalJSON.
	marshalers map[string]bool
	// fileOf maps a declaration position to its file.
	fileOf map[*ast.File]map[string]string // file -> import alias -> path
}

// source is the parsed server.
type source struct {
	fset *token.FileSet
	root string // the server directory (holding internal/)
	pkgs map[string]*pkg
}

// load parses every non-test package under root/internal.
func load(root string) (*source, error) {
	src := &source{fset: token.NewFileSet(), root: root, pkgs: map[string]*pkg{}}
	base := filepath.Join(root, "internal")
	err := filepath.WalkDir(base, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if d.Name() == "testdata" {
			return filepath.SkipDir
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		var p *pkg
		for _, e := range entries {
			n := e.Name()
			if e.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(src.fset, filepath.Join(path, n), nil, parser.ParseComments)
			if err != nil {
				return err
			}
			if p == nil {
				rel, _ := filepath.Rel(root, path)
				p = &pkg{path: modulePath + "/" + filepath.ToSlash(rel), name: f.Name.Name, dir: path, funcs: map[string][]*ast.FuncDecl{},
					types: map[string]*ast.TypeSpec{}, values: map[string]ast.Expr{}, marshalers: map[string]bool{}, fileOf: map[*ast.File]map[string]string{}}
			}
			p.add(f)
		}
		if p != nil {
			src.pkgs[p.path] = p
		}
		return nil
	})
	return src, err
}

// add indexes one file of the package.
func (p *pkg) add(f *ast.File) {
	p.files = append(p.files, f)
	imports := map[string]string{}
	for _, im := range f.Imports {
		path, _ := strconv.Unquote(im.Path.Value)
		alias := path[strings.LastIndex(path, "/")+1:]
		if im.Name != nil {
			alias = im.Name.Name
		}
		imports[alias] = path
	}
	p.fileOf[f] = imports
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			p.funcs[d.Name.Name] = append(p.funcs[d.Name.Name], d)
			if d.Name.Name == "MarshalJSON" && d.Recv != nil && len(d.Recv.List) == 1 {
				p.marshalers[recvName(d)] = true
			}
		case *ast.GenDecl:
			for _, sp := range d.Specs {
				switch sp := sp.(type) {
				case *ast.TypeSpec:
					p.types[sp.Name.Name] = sp
				case *ast.ValueSpec:
					for i, n := range sp.Names {
						if i < len(sp.Values) {
							p.values[n.Name] = sp.Values[i]
						}
					}
				}
			}
		}
	}
}

// recvName is a method's receiver type name.
func recvName(fd *ast.FuncDecl) string {
	if fd.Recv == nil || len(fd.Recv.List) == 0 {
		return ""
	}
	t := fd.Recv.List[0].Type
	if s, ok := t.(*ast.StarExpr); ok {
		t = s.X
	}
	if id, ok := t.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

// fileFor returns the file holding a node of the package.
func (p *pkg) fileFor(n ast.Node) *ast.File {
	for _, f := range p.files {
		if f.Pos() <= n.Pos() && n.End() <= f.End() {
			return f
		}
	}
	return nil
}

// scope is where an expression is read: a package, its file and the enclosing function body.
type scope struct {
	src  *source
	p    *pkg
	file *ast.File
	fn   *ast.BlockStmt
	// params are the enclosing function's parameters (name -> type).
	params map[string]ast.Expr
}

func (s *source) scopeOf(p *pkg, fd *ast.FuncDecl) scope {
	sc := scope{src: s, p: p, file: p.fileFor(fd), fn: fd.Body, params: map[string]ast.Expr{}}
	addFields := func(fl *ast.FieldList) {
		if fl == nil {
			return
		}
		for _, f := range fl.List {
			for _, n := range f.Names {
				sc.params[n.Name] = f.Type
			}
		}
	}
	addFields(fd.Recv)
	addFields(fd.Type.Params)
	return sc
}

// imported resolves a package alias used in the scope's file.
func (sc scope) imported(alias string) *pkg {
	if sc.file == nil {
		return nil
	}
	return sc.src.pkgs[sc.p.fileOf[sc.file][alias]]
}

// local finds the expression assigned to a local name in the function (the last one written
// before pos), or nil.
func (sc scope) local(name string, pos token.Pos) ast.Expr {
	if sc.fn == nil {
		return nil
	}
	var found ast.Expr
	ast.Inspect(sc.fn, func(n ast.Node) bool {
		if n == nil || n.Pos() > pos {
			return n == nil || n.Pos() <= pos
		}
		switch n := n.(type) {
		case *ast.AssignStmt:
			if len(n.Lhs) == len(n.Rhs) {
				for i, l := range n.Lhs {
					if id, ok := l.(*ast.Ident); ok && id.Name == name {
						found = n.Rhs[i]
					}
				}
			}
		case *ast.ValueSpec:
			for i, id := range n.Names {
				if id.Name == name && i < len(n.Values) {
					found = n.Values[i]
				}
			}
		}
		return true
	})
	return found
}

// str resolves a string expression: literals, + and named constants.
func (sc scope) str(e ast.Expr, depth int) (string, bool) {
	if depth > 6 {
		return "", false
	}
	switch e := e.(type) {
	case *ast.BasicLit:
		if e.Kind == token.STRING {
			v, err := strconv.Unquote(e.Value)
			return v, err == nil
		}
	case *ast.ParenExpr:
		return sc.str(e.X, depth+1)
	case *ast.BinaryExpr:
		if e.Op == token.ADD {
			a, ok1 := sc.str(e.X, depth+1)
			b, ok2 := sc.str(e.Y, depth+1)
			return a + b, ok1 && ok2
		}
	case *ast.Ident:
		if v := sc.local(e.Name, e.Pos()); v != nil {
			return sc.str(v, depth+1)
		}
		if v, ok := sc.p.values[e.Name]; ok {
			return scope{src: sc.src, p: sc.p, file: sc.p.fileFor(v)}.str(v, depth+1)
		}
	case *ast.SelectorExpr:
		if x, ok := e.X.(*ast.Ident); ok {
			if q := sc.imported(x.Name); q != nil {
				if v, ok := q.values[e.Sel.Name]; ok {
					return scope{src: sc.src, p: q, file: q.fileFor(v)}.str(v, depth+1)
				}
			}
		}
	}
	return "", false
}

// position is "internal/x/y.go:12" for a node.
func (s *source) position(n ast.Node) string {
	pos := s.fset.Position(n.Pos())
	rel, err := filepath.Rel(s.root, pos.Filename)
	if err != nil {
		rel = pos.Filename
	}
	return fmt.Sprintf("%s:%d", filepath.ToSlash(rel), pos.Line)
}

// sortedKeys returns a map's keys in order.
func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
