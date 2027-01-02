package httpcontract

import (
	"strings"
	"testing"
)

// pageFixture writes a source project holding the httpx router and a
// httpserver package that declares the policy constants pages refer to, then
// the given page source under internal/pages/demo.
func pageFixture(t *testing.T, page string) string {
	t.Helper()
	dir := routeFixture(t)
	writeFixture(t, dir, "internal/httpserver/policy.go", `package httpserver

const PolicyRateLimit = "ratelimit"

// PolicyOptional is spelled out as an expression to prove the reader
// evaluates constants instead of matching literal text.
const PolicyOptional = "opt" + "ional"

const prefix = "api"

func Prefix() string { return prefix }
`)
	writeFixture(t, dir, "internal/pages/demo/page.go", page)
	return dir
}

func readDemoPage(t *testing.T, dir string) ([]Route, error) {
	t.Helper()
	return readPage(dir, "internal/pages/demo", "example.com/source", nil, false)
}

// TestReadPageResolvesConstantsOfAnImportedPackage covers the ordinary case:
// a page names its policies through the httpserver constants, exactly as the
// pages of a real project do.
func TestReadPageResolvesConstantsOfAnImportedPackage(t *testing.T) {
	t.Parallel()
	dir := pageFixture(t, `package demo

import (
	"net/http"

	"example.com/source/internal/httpserver"
	"example.com/source/internal/httpx"
)

type Page struct{}

func (p *Page) Register(router *httpx.Router) {
	router.Get("/tags", p.Index, httpx.Name("demo.index"),
		httpx.Policy(httpserver.PolicyOptional))
	router.Get("/tag", p.Show, httpx.Name("demo.show"),
		httpx.Policy(httpserver.PolicyOptional), httpx.Policy(httpserver.PolicyRateLimit))
}

func (p *Page) Index(http.ResponseWriter, *http.Request) {}

func (p *Page) Show(http.ResponseWriter, *http.Request) {}
`)
	routes, err := readDemoPage(t, dir)
	if err != nil {
		t.Fatalf("readPage: %v", err)
	}
	var got []string
	for _, route := range routes {
		got = append(got, route.Name+" "+route.Method+" "+route.Path+" "+strings.Join(route.Policies, "+"))
	}
	want := []string{
		"demo.index GET /tags optional",
		"demo.show GET /tag optional+ratelimit",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("routes:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, route := range routes {
		if route.Kind != "page" || route.Module != "demo" {
			t.Errorf("route %+v is not a demo page route", route)
		}
	}
}

// TestReadPageResolvesAliasedPackageImport proves the alias decides which
// package a selector names, so the scan does not depend on the package being
// imported under its own directory name.
func TestReadPageResolvesAliasedPackageImport(t *testing.T) {
	t.Parallel()
	dir := pageFixture(t, `package demo

import (
	"net/http"

	server "example.com/source/internal/httpserver"
	hx "example.com/source/internal/httpx"
)

type Page struct{}

func (p *Page) Register(router *hx.Router) {
	router.Get("/aliased", p.Index, hx.Name("demo.aliased"),
		hx.Policy(server.PolicyRateLimit))
}

func (p *Page) Index(http.ResponseWriter, *http.Request) {}
`)
	routes, err := readDemoPage(t, dir)
	if err != nil {
		t.Fatalf("readPage: %v", err)
	}
	if len(routes) != 1 || routes[0].Path != "/aliased" || routes[0].Name != "demo.aliased" || strings.Join(routes[0].Policies, "+") != "ratelimit" {
		t.Fatalf("routes = %+v, want the aliased import's policy", routes)
	}
}

// TestReadPageReadsRequireChains proves the chained registration form —
// router.Require(...).Get(...) — carries its policies into the route, whether
// the chain is spelled inline or through a group variable.
func TestReadPageReadsRequireChains(t *testing.T) {
	t.Parallel()
	dir := pageFixture(t, `package demo

import (
	"net/http"

	"example.com/source/internal/httpserver"
	"example.com/source/internal/httpx"
)

type Page struct{}

func (p *Page) Register(router *httpx.Router) {
	router.Require(httpserver.PolicyOptional).Get("/chain", p.Index, httpx.Name("demo.chain"))
	admin := router.Group("/admin").Require(httpserver.PolicyOptional, httpserver.PolicyRateLimit)
	admin.Get("/panel", p.Index, httpx.Name("demo.panel"))
}

func (p *Page) Index(http.ResponseWriter, *http.Request) {}
`)
	routes, err := readDemoPage(t, dir)
	if err != nil {
		t.Fatalf("readPage: %v", err)
	}
	var got []string
	for _, route := range routes {
		got = append(got, route.Name+" "+route.Path+" "+strings.Join(route.Policies, "+"))
	}
	want := []string{
		"demo.chain /chain optional",
		"demo.panel /admin/panel optional+ratelimit",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("routes:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestReadPageKeepsUnresolvableConstantsIllegal proves the reader refuses to
// guess: a constant of a package outside the module, a constant the package
// does not declare, and a package the file never imported all leave the route
// illegal instead of producing a policy the source does not state.
func TestReadPageKeepsUnresolvableConstantsIllegal(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		page string
	}{
		{
			name: "constant from another module",
			page: `package demo

import (
	"net/http"

	"example.com/elsewhere/policies"
	"example.com/source/internal/httpx"
)

type Page struct{}

func (p *Page) Register(router *httpx.Router) {
	router.Get("/out", p.Index, httpx.Name("demo.out"), httpx.Policy(policies.Guard))
}

func (p *Page) Index(http.ResponseWriter, *http.Request) {}
`,
		},
		{
			name: "constant the package does not declare",
			page: `package demo

import (
	"net/http"

	"example.com/source/internal/httpserver"
	"example.com/source/internal/httpx"
)

type Page struct{}

func (p *Page) Register(router *httpx.Router) {
	router.Get("/missing", p.Index, httpx.Name("demo.missing"), httpx.Policy(httpserver.PolicyUnknown))
}

func (p *Page) Index(http.ResponseWriter, *http.Request) {}
`,
		},
		{
			name: "function result is not a constant",
			page: `package demo

import (
	"net/http"

	"example.com/source/internal/httpserver"
	"example.com/source/internal/httpx"
)

type Page struct{}

func (p *Page) Register(router *httpx.Router) {
	router.Get("/call", p.Index, httpx.Name("demo.call"), httpx.Policy(httpserver.Prefix()))
}

func (p *Page) Index(http.ResponseWriter, *http.Request) {}
`,
		},
		{
			name: "package prefix that is not imported",
			page: `package demo

import (
	"net/http"

	"example.com/source/internal/httpx"
)

type Page struct{}

func (p *Page) Register(router *httpx.Router) {
	router.Get("/ghost", p.Index, httpx.Name("demo.ghost"), httpx.Policy(httpserver.PolicyOptional))
}

func (p *Page) Index(http.ResponseWriter, *http.Request) {}
`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := pageFixture(t, tc.page)
			routes, err := readDemoPage(t, dir)
			if err == nil {
				t.Fatalf("readPage = %+v, want it reported as illegal", routes)
			}
			if !strings.Contains(err.Error(), "expected static page route, Group or Require") {
				t.Fatalf("err = %v, want the static route error", err)
			}
		})
	}
}

// TestReadPageResolvesConstantsOfANestedImportedPackage covers a package that
// builds its own constants from the constants of another one.
func TestReadPageResolvesConstantsOfANestedImportedPackage(t *testing.T) {
	t.Parallel()
	dir := pageFixture(t, `package demo

import (
	"net/http"

	"example.com/source/internal/httpserver"
	"example.com/source/internal/httpx"
)

type Page struct{}

func (p *Page) Register(router *httpx.Router) {
	router.Get("/nested", p.Index, httpx.Name("demo.nested"), httpx.Policy(httpserver.Nested))
}

func (p *Page) Index(http.ResponseWriter, *http.Request) {}
`)
	writeFixture(t, dir, "internal/httpserver/nested.go", `package httpserver

import "example.com/source/internal/httpx"

const Nested = httpx.OperationName

var _ = 0
`)
	writeFixture(t, dir, "internal/httpx/constants.go", `package httpx

const OperationName = "operation"
`)
	routes, err := readDemoPage(t, dir)
	if err != nil {
		t.Fatalf("readPage: %v", err)
	}
	if len(routes) != 1 || strings.Join(routes[0].Policies, "+") != "operation" {
		t.Fatalf("routes = %+v, want the nested constant's value", routes)
	}
}
