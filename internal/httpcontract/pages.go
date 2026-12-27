package httpcontract

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/Xwudao/weld/internal/project"
)

// pageRoutes reads Register methods without compiling or executing the project.
// Overlay includes files not yet on disk during add --dry-run. Inertia pages
// belong to route discovery, never to the JSON API contract.
func pageRoutes(dir string, m *project.Manifest, overlay map[string][]byte, namedOnly bool) *RouteTable {
	table := &RouteTable{Routes: []Route{}}
	for _, page := range m.Pages {
		rel := "internal/pages/" + page.Name
		routes, err := readPage(dir, rel, m.Module, overlay, namedOnly)
		if err != nil {
			table.Unread = append(table.Unread, fmt.Sprintf("inertia: %s: %v", rel, err))
			continue
		}
		table.Routes = append(table.Routes, routes...)
	}
	sort.SliceStable(table.Routes, func(i, j int) bool {
		a, b := table.Routes[i], table.Routes[j]
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		return a.Method < b.Method
	})
	sort.Strings(table.Unread)
	return table
}

type pageReader struct {
	fset      *token.FileSet
	httpx     string
	constants map[string]string
	groups    map[string]mount
}

func readPage(dir, rel, module string, overlay map[string][]byte, namedOnly bool) ([]Route, error) {
	base := filepath.Join(dir, filepath.FromSlash(rel))
	files := map[string]bool{}
	entries, err := os.ReadDir(base)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		match, err := build.Default.MatchFile(base, name)
		if err != nil {
			return nil, err
		}
		if match {
			files[name] = true
		}
	}
	for path := range overlay {
		if strings.HasPrefix(path, rel+"/") && filepath.ToSlash(filepath.Dir(path)) == rel && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
			files[filepath.Base(path)] = true
		}
	}
	var names []string
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	r := pageReader{fset: token.NewFileSet(), constants: map[string]string{}, groups: map[string]mount{}}
	var register *ast.FuncDecl
	for _, name := range names {
		path := rel + "/" + name
		var src any
		if b, ok := overlay[path]; ok {
			src = b
		}
		f, err := parser.ParseFile(r.fset, filepath.Join(base, name), src, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		for _, decl := range f.Decls {
			if d, ok := decl.(*ast.GenDecl); ok {
				r.constantsFrom(d)
				continue
			}
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name.Name != "Register" || fn.Recv == nil {
				continue
			}
			recv := fn.Recv.List[0].Type
			if star, ok := recv.(*ast.StarExpr); ok {
				recv = star.X
			}
			if id, ok := recv.(*ast.Ident); !ok || id.Name != "Page" {
				continue
			}
			if register != nil {
				return nil, fmt.Errorf("multiple Page.Register methods")
			}
			register = fn
			for _, imp := range f.Imports {
				if p, _ := strconv.Unquote(imp.Path.Value); p == module+"/internal/httpx" {
					r.httpx = "httpx"
					if imp.Name != nil {
						r.httpx = imp.Name.Name
					}
				}
			}
		}
	}
	if register == nil || register.Body == nil || len(register.Type.Params.List) != 1 || len(register.Type.Params.List[0].Names) != 1 {
		if namedOnly {
			return nil, nil
		}
		return nil, fmt.Errorf("expected Page.Register(router *httpx.Router)")
	}
	// Existing unnamed pages may use arbitrary registration helpers. Their
	// dynamic routes are reported by the listing, not needed for URL generation.
	if namedOnly {
		named := false
		ast.Inspect(register.Body, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "Name" {
				id, ok := sel.X.(*ast.Ident)
				if ok && id.Name == r.httpx {
					named = true
				}
			}
			return !named
		})
		if !named {
			return nil, nil
		}
	}
	r.groups[register.Type.Params.List[0].Names[0].Name] = mount{}
	var routes []Route
	for _, stmt := range register.Body.List {
		switch s := stmt.(type) {
		case *ast.DeclStmt:
			if d, ok := s.Decl.(*ast.GenDecl); ok && d.Tok == token.CONST {
				r.constantsFrom(d)
				continue
			}
		case *ast.AssignStmt:
			if len(s.Lhs) == 1 && len(s.Rhs) == 1 {
				if _, field := s.Lhs[0].(*ast.SelectorExpr); field {
					if _, ok := r.group(s.Rhs[0]); ok {
						continue
					}
				}
				if id, ok := s.Lhs[0].(*ast.Ident); ok {
					if g, ok := r.group(s.Rhs[0]); ok {
						r.groups[id.Name] = g
						continue
					}
					if v, ok := r.str(s.Rhs[0]); ok {
						r.constants[id.Name] = v
						continue
					}
				}
			}
		case *ast.ExprStmt:
			if c, ok := s.X.(*ast.CallExpr); ok {
				if route, ok := r.registration(c); ok {
					route.Module = filepath.Base(rel)
					routes = append(routes, route)
					continue
				}
			}
		case *ast.ReturnStmt:
			return routes, nil
		}
		pos := r.fset.Position(stmt.Pos())
		return nil, fmt.Errorf("%s:%d: expected static page route, Group or Require", filepath.Base(pos.Filename), pos.Line)
	}
	return routes, nil
}

func (r *pageReader) constantsFrom(d *ast.GenDecl) {
	if d.Tok != token.CONST {
		return
	}
	for _, spec := range d.Specs {
		v := spec.(*ast.ValueSpec)
		for i, id := range v.Names {
			if i < len(v.Values) {
				if val, ok := r.str(v.Values[i]); ok {
					r.constants[id.Name] = val
				}
			}
		}
	}
}

func (r *pageReader) str(expr ast.Expr) (string, bool) {
	switch v := expr.(type) {
	case *ast.BasicLit:
		if v.Kind == token.STRING {
			s, err := strconv.Unquote(v.Value)
			return s, err == nil
		}
	case *ast.Ident:
		s, ok := r.constants[v.Name]
		return s, ok
	case *ast.BinaryExpr:
		if v.Op == token.ADD {
			a, ok := r.str(v.X)
			b, ok2 := r.str(v.Y)
			return a + b, ok && ok2
		}
	case *ast.ParenExpr:
		return r.str(v.X)
	}
	return "", false
}

func (r *pageReader) group(expr ast.Expr) (mount, bool) {
	if id, ok := expr.(*ast.Ident); ok {
		m, ok := r.groups[id.Name]
		m.policies = append([]string(nil), m.policies...)
		return m, ok
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok || len(call.Args) == 0 {
		return mount{}, false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return mount{}, false
	}
	m, ok := r.group(sel.X)
	if !ok {
		return mount{}, false
	}
	switch sel.Sel.Name {
	case "Group":
		p, ok := r.str(call.Args[0])
		m.prefix = joinRoute(m.prefix, p)
		return m, ok
	case "Require":
		for _, arg := range call.Args {
			s, ok := r.str(arg)
			if !ok {
				return mount{}, false
			}
			m.policies = append(m.policies, s)
		}
		return m, true
	}
	return mount{}, false
}

func (r *pageReader) registration(call *ast.CallExpr) (Route, bool) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return Route{}, false
	}
	m, ok := r.group(sel.X)
	if !ok {
		return Route{}, false
	}
	value := func(expr ast.Expr) (string, error) {
		s, ok := r.str(expr)
		if !ok {
			return "", fmt.Errorf("expected string constant")
		}
		return s, nil
	}
	option := func(expr ast.Expr) string {
		fn, ok := expr.(*ast.SelectorExpr)
		if !ok {
			return ""
		}
		alias, ok := fn.X.(*ast.Ident)
		if !ok || alias.Name != r.httpx {
			return ""
		}
		return fn.Sel.Name
	}
	route, ok := readRegistration(call, sel, m, value, option)
	route.Kind = "page"
	return route, ok
}
