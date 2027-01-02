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
	// dir and module locate module-internal packages so a selector such as
	// httpserver.PolicyOptional resolves to the const declared there.
	dir    string
	module string
	// imports is the alias map of the file being read; it decides what a
	// selector's package name means at that point.
	imports fileImports
	// packages caches the string constants of each imported package by import
	// path, and loading breaks a cycle between two packages' constants.
	packages map[string]map[string]string
	loading  map[string]bool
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
	r := pageReader{
		fset: token.NewFileSet(), constants: map[string]string{}, groups: map[string]mount{},
		dir: dir, module: module, imports: fileImports{},
		packages: map[string]map[string]string{}, loading: map[string]bool{},
	}
	var register *ast.FuncDecl
	// registerImports is the alias map of the file that declares Register; the
	// body is read under it, whatever file the constants came from.
	var registerImports fileImports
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
		r.imports = importsOf(f)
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
			registerImports = r.imports
			r.httpx = r.imports.aliasOf(module + "/internal/httpx")
		}
	}
	if register == nil || register.Body == nil || len(register.Type.Params.List) != 1 || len(register.Type.Params.List[0].Names) != 1 {
		if namedOnly {
			return nil, nil
		}
		return nil, fmt.Errorf("expected Page.Register(router *httpx.Router)")
	}
	r.imports = registerImports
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
	r.constsFrom(d, r.constants)
}

// constsFrom records the string constants of one decl into into, so the same
// reading serves the page's own constants and those of an imported package.
func (r *pageReader) constsFrom(d *ast.GenDecl, into map[string]string) {
	if d.Tok != token.CONST {
		return
	}
	for _, spec := range d.Specs {
		v, ok := spec.(*ast.ValueSpec)
		if !ok {
			continue
		}
		for i, id := range v.Names {
			if i < len(v.Values) {
				if val, ok := r.str(v.Values[i]); ok {
					into[id.Name] = val
				}
			}
		}
	}
}

// fileImports maps the package names a file refers to onto their import paths,
// honouring alias imports.
type fileImports map[string]string

func importsOf(f *ast.File) fileImports {
	imports := fileImports{}
	for _, imp := range f.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		name := path
		if i := strings.LastIndex(name, "/"); i >= 0 {
			name = name[i+1:]
		}
		if imp.Name != nil {
			name = imp.Name.Name
		}
		if name == "" || name == "_" || name == "." {
			continue
		}
		imports[name] = path
	}
	return imports
}

// aliasOf reports the name a file refers to importPath by, or "" when the file
// does not import it.
func (i fileImports) aliasOf(importPath string) string {
	for name, path := range i {
		if path == importPath {
			return name
		}
	}
	return ""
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
	case *ast.SelectorExpr:
		// A constant declared in another package of this module, reached
		// through the import the file gave it.
		alias, ok := v.X.(*ast.Ident)
		if !ok {
			return "", false
		}
		path, ok := r.imports[alias.Name]
		if !ok {
			return "", false
		}
		consts, ok := r.packageConsts(path)
		if !ok {
			return "", false
		}
		s, ok := consts[v.Sel.Name]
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

// packageConsts reads the string constants of a module-internal package
// without compiling it. Anything it cannot resolve — a package outside the
// module, a value that is not a string constant, a file it cannot parse —
// leaves the constant unknown, so the caller keeps reporting the route as
// illegal instead of guessing.
func (r *pageReader) packageConsts(importPath string) (map[string]string, bool) {
	if consts, ok := r.packages[importPath]; ok {
		return consts, consts != nil
	}
	if r.loading[importPath] {
		return nil, false
	}
	dir, ok := r.moduleDir(importPath)
	if !ok {
		r.packages[importPath] = nil
		return nil, false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		r.packages[importPath] = nil
		return nil, false
	}
	r.loading[importPath] = true
	defer delete(r.loading, importPath)
	consts := map[string]string{}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		if match, err := build.Default.MatchFile(dir, name); err == nil && match {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		f, err := parser.ParseFile(r.fset, filepath.Join(dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			continue
		}
		saved := r.imports
		r.imports = importsOf(f)
		for _, decl := range f.Decls {
			if d, ok := decl.(*ast.GenDecl); ok {
				r.constsFrom(d, consts)
			}
		}
		r.imports = saved
	}
	r.packages[importPath] = consts
	return consts, true
}

// moduleDir turns an import path into the source directory this module holds
// it in; a path outside the module has none.
func (r *pageReader) moduleDir(importPath string) (string, bool) {
	if r.module == "" || r.dir == "" {
		return "", false
	}
	if importPath == r.module {
		return r.dir, true
	}
	rest, ok := strings.CutPrefix(importPath, r.module+"/")
	if !ok {
		return "", false
	}
	return filepath.Join(r.dir, filepath.FromSlash(rest)), true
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
