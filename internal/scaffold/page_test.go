package scaffold

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Xwudao/weld/internal/project"
)

func addPage(t *testing.T, dir, name string, withDeps bool) *Result {
	t.Helper()
	result, err := AddPage(Request{Dir: dir, Catalog: newCatalog(), WithDependencies: withDeps}, name)
	if err != nil {
		t.Fatalf("AddPage %s: %v", name, err)
	}
	if err := result.Apply(); err != nil {
		t.Fatalf("Apply add page %s: %v", name, err)
	}
	return result
}

func TestValidatePageName(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"articles", "home", "about", "a1", "orders"} {
		if err := ValidatePageName(name); err != nil {
			t.Errorf("ValidatePageName(%q) = %v, want nil", name, err)
		}
	}
	// Not a canonical Go package / URL segment, a Go keyword, a reserved path,
	// or a path traversal attempt.
	for _, name := range []string{"", "Articles", "articles-1", "1articles", "_articles", "articles_1", "range", "func", "api", "assets", "../evil", "a/b", "/abs"} {
		if err := ValidatePageName(name); err == nil {
			t.Errorf("ValidatePageName(%q) = nil, want an error", name)
		}
	}
}

func TestAddPageCRUD(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "inertia")
	req := Request{Dir: dir, Catalog: newCatalog(), PageCRUD: true}
	result, err := AddPage(req, "article")
	if err != nil {
		t.Fatal(err)
	}
	if err := result.Apply(); err != nil {
		t.Fatal(err)
	}
	if again, err := AddPage(req, "article"); err != nil || len(again.Operations) != 0 {
		t.Fatal("CRUD not idempotent")
	}
	addPage(t, dir, "other", false)
	if _, err := AddPage(req, "other"); err == nil {
		t.Fatal("overwrote existing index page")
	}
	gofmtCheck(t, dir)
	if !buildAndTestGeneratedProject(t, dir) {
		t.Skip("generated project dependencies unavailable")
	}
}

func TestAddPageRequiresInertia(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	manifestBefore := readFile(t, filepath.Join(dir, project.ManifestName))

	_, err := AddPage(Request{Dir: dir, Catalog: newCatalog()}, "articles")
	if err == nil {
		t.Fatal("AddPage without inertia succeeded, want a requirement error")
	}
	requirement, ok := err.(*PageRequirementError)
	if !ok {
		t.Fatalf("error = %T %v, want *PageRequirementError", err, err)
	}
	if requirement.Name != "articles" {
		t.Fatalf("requirement.Name = %q, want articles", requirement.Name)
	}
	// The CLI prefixes its errors with "weld: "; the message itself must name the
	// page and the missing capability.
	if got := "weld: " + err.Error(); !strings.HasPrefix(got, `weld: page "articles" requires capability "inertia"`) {
		t.Fatalf("message = %q", got)
	}
	if got := readFile(t, filepath.Join(dir, project.ManifestName)); got != manifestBefore {
		t.Fatal("a refused add page changed weld.json")
	}
	for _, path := range []string{"internal/pages/articles", "web/src/pages/Articles", "internal/inertiaapp"} {
		if _, statErr := os.Stat(filepath.Join(dir, path)); !os.IsNotExist(statErr) {
			t.Errorf("a refused add page wrote %s", path)
		}
	}
}

func TestAddPageWithDependenciesInstallsInertiaAndPage(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())

	result, err := AddPage(Request{Dir: dir, Catalog: newCatalog(), WithDependencies: true}, "articles")
	if err != nil {
		t.Fatalf("AddPage articles: %v", err)
	}
	// Planning alone writes nothing; files appear only when Apply runs.
	if _, statErr := os.Stat(filepath.Join(dir, "internal/pages/articles")); !os.IsNotExist(statErr) {
		t.Fatal("AddPage wrote files before Apply")
	}
	if err := result.Apply(); err != nil {
		t.Fatalf("Apply add page articles: %v", err)
	}
	if got, want := strings.Join(result.Installed, ","), "config,loom,http,inertia"; got != want {
		t.Fatalf("installed = %q, want %q", got, want)
	}
	for _, path := range []string{
		"internal/pages/articles/page.go",
		"internal/pages/articles/page_test.go",
		"web/src/pages/Articles/Index.tsx",
		"internal/pages/home/page.go",
		"internal/inertiaapp/app.go",
	} {
		if _, statErr := os.Stat(filepath.Join(dir, path)); statErr != nil {
			t.Errorf("expected %s: %v", path, statErr)
		}
	}
	di := readFile(t, filepath.Join(dir, "internal/di/di.go"))
	for _, want := range []string{
		`articlespage "example.com/demo/internal/pages/articles"`,
		"loom.Provide(articlespage.NewPage)",
		"articlespagePage.Register(base)",
	} {
		if !strings.Contains(di, want) {
			t.Errorf("di.go is missing %q:\n%s", want, di)
		}
	}
	manifest := mustLoad(t, dir)
	if !manifest.HasPage("articles") || manifest.PageVersion("articles") != "0.2.0" {
		t.Fatalf("page not recorded: %+v", manifest.Pages)
	}
	entry, ok := manifest.FileEntry("internal/pages/articles/page.go")
	if !ok {
		t.Fatalf("page file not recorded: %+v", manifest.Files)
	}
	if entry.Capability != "page:articles" || entry.Role != project.RoleSeam {
		t.Fatalf("page file record = %+v, want capability page:articles and role seam", entry)
	}
	if len(manifest.Drift(dir)) != 0 {
		t.Fatalf("drift after add page: %+v", manifest.Drift(dir))
	}
	gofmtCheck(t, dir)
}

func TestAddPageIsIdempotent(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	addPage(t, dir, "articles", true)
	manifestBefore := readFile(t, filepath.Join(dir, project.ManifestName))
	pageBefore := readFile(t, filepath.Join(dir, "internal/pages/articles/page.go"))

	// Registering the same page again is a no-op that reports drift instead.
	edited(t, dir, "internal/pages/articles/page.go", pageBefore+"\n// local edit\n")
	result, err := AddPage(Request{Dir: dir, Catalog: newCatalog(), WithDependencies: true}, "articles")
	if err != nil {
		t.Fatalf("AddPage articles again: %v", err)
	}
	if len(result.Operations) != 0 {
		t.Fatalf("repeated AddPage planned %d operations", len(result.Operations))
	}
	notes := strings.Join(result.Notes, "\n")
	if !strings.Contains(notes, "already installed") {
		t.Fatalf("notes = %v, want an already-installed note", notes)
	}
	if !strings.Contains(notes, "internal/pages/articles/page.go") {
		t.Fatalf("notes = %v, want the edited file reported", notes)
	}
	if got := readFile(t, filepath.Join(dir, "internal/pages/articles/page.go")); got != pageBefore+"\n// local edit\n" {
		t.Fatal("repeated AddPage rewrote the edited page")
	}
	_ = manifestBefore
}

func TestAddPageRejectsExistingGoPackage(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "inertia")
	writeProjectFile(t, dir, "internal/pages/articles/hand.go", "package articles\n")

	_, err := AddPage(Request{Dir: dir, Catalog: newCatalog()}, "articles")
	if err == nil || !strings.Contains(err.Error(), "--adopt") {
		t.Fatalf("AddPage over a hand-written package = %v, want a conflict naming --adopt", err)
	}
	if got := readFile(t, filepath.Join(dir, "internal/pages/articles/hand.go")); got != "package articles\n" {
		t.Fatal("the conflict modified the hand-written package")
	}
}

func TestAddPageRejectsExistingReactDirectory(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "inertia")
	writeProjectFile(t, dir, "web/src/pages/Articles/Index.tsx", "export default function Index() { return null }\n")

	_, err := AddPage(Request{Dir: dir, Catalog: newCatalog()}, "articles")
	if err == nil || !strings.Contains(err.Error(), "React page directory already exists") {
		t.Fatalf("AddPage over an existing component directory = %v, want a conflict", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "internal/pages/articles")); !os.IsNotExist(statErr) {
		t.Fatal("the conflict still wrote the Go package")
	}
}

func TestAddPageWithDependenciesFailsOnInstalledWeb(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "web")
	manifestBefore := readFile(t, filepath.Join(dir, project.ManifestName))

	_, err := AddPage(Request{Dir: dir, Catalog: newCatalog(), WithDependencies: true}, "articles")
	if err == nil {
		t.Fatal("AddPage with dependencies on a web project succeeded, want an exclusive-group error")
	}
	if !strings.Contains(err.Error(), `frontend capability "web" is already installed`) {
		t.Fatalf("error = %v, want the frontend conflict", err)
	}
	if got := readFile(t, filepath.Join(dir, project.ManifestName)); got != manifestBefore {
		t.Fatal("the refusal changed weld.json")
	}
	for _, path := range []string{"internal/pages/articles", "web/src/pages/Articles"} {
		if _, statErr := os.Stat(filepath.Join(dir, path)); !os.IsNotExist(statErr) {
			t.Errorf("the refusal wrote %s", path)
		}
	}
}

const adoptablePage = `package blog

import (
	"net/http"

	"example.com/demo/internal/httpx"
	"example.com/demo/internal/inertiaapp"
)

// Page is hand-written.
type Page struct {
	app *inertiaapp.App
}

func NewPage(app *inertiaapp.App) *Page { return &Page{app: app} }

func (p *Page) Register(router *httpx.Router) {
	router.Get("/blog", p.Index)
}

func (p *Page) Index(w http.ResponseWriter, r *http.Request) {
	p.app.Render(w, r, "Blog/Index", inertiaapp.Props{"title": "Blog"})
}
`

func TestAddPageAdoptsHandWrittenPackage(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "inertia")
	writeProjectFile(t, dir, "internal/pages/blog/page.go", adoptablePage)

	unregistered, err := UnregisteredPages(dir, mustLoad(t, dir))
	if err != nil {
		t.Fatalf("UnregisteredPages: %v", err)
	}
	if got := strings.Join(unregistered, ","); got != "blog" {
		t.Fatalf("UnregisteredPages = %q, want blog", got)
	}

	result, err := AddPage(Request{Dir: dir, Catalog: newCatalog(), Adopt: true}, "blog")
	if err != nil {
		t.Fatalf("AddPage --adopt: %v", err)
	}
	for _, operation := range result.Operations {
		if strings.HasPrefix(operation.Path, "internal/pages/blog/") {
			t.Errorf("adopt planned to write the hand-written page file: %s", operation.Path)
		}
	}
	if err := result.Apply(); err != nil {
		t.Fatalf("Apply --adopt: %v", err)
	}
	if got := readFile(t, filepath.Join(dir, "internal/pages/blog/page.go")); got != adoptablePage {
		t.Fatal("adopt rewrote the hand-written package")
	}
	manifest := mustLoad(t, dir)
	if !manifest.HasPage("blog") {
		t.Fatalf("adopted page not recorded: %+v", manifest.Pages)
	}
	for _, file := range manifest.Files {
		if strings.HasPrefix(file.Path, "internal/pages/blog/") {
			t.Errorf("adopt tracked %s as a managed file", file.Path)
		}
	}
	unregistered, err = UnregisteredPages(dir, manifest)
	if err != nil {
		t.Fatalf("UnregisteredPages after adopt: %v", err)
	}
	if len(unregistered) != 0 {
		t.Fatalf("UnregisteredPages after adopt = %v, want none", unregistered)
	}
	di := readFile(t, filepath.Join(dir, "internal/di/di.go"))
	if !strings.Contains(di, "blogpagePage.Register(base)") {
		t.Fatalf("adopted page is not mounted:\n%s", di)
	}
	gofmtCheck(t, dir)
}

func TestPageContractRejectsNamesWithoutSignatures(t *testing.T) {
	for _, bad := range []string{"var NewPage = 1", "func NewPage() int {return 1}"} {
		dir := t.TempDir()
		writeProjectFile(t, dir, "page.go", "package blog\ntype Page struct{}\n"+bad+"\nfunc (p *Page) Register(r *httpx.Router) {}\n")
		if err := CheckPageContract(dir, "blog"); err == nil || !strings.Contains(err.Error(), "NewPage") {
			t.Fatalf("accepted %s: %v", bad, err)
		}
	}
}

func TestAddPageAdoptRejectsIncompleteContract(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "inertia")
	writeProjectFile(t, dir, "internal/pages/blog/page.go", "package blog\n\ntype Page struct{}\n\nfunc NewPage() *Page { return &Page{} }\n")
	manifestBefore := readFile(t, filepath.Join(dir, project.ManifestName))

	_, err := AddPage(Request{Dir: dir, Catalog: newCatalog(), Adopt: true}, "blog")
	if err == nil || !strings.Contains(err.Error(), "does not declare Register") {
		t.Fatalf("adopt an incomplete package = %v, want the missing Register declaration", err)
	}
	if got := readFile(t, filepath.Join(dir, project.ManifestName)); got != manifestBefore {
		t.Fatal("a refused adopt changed weld.json")
	}
	if _, err := AddPage(Request{Dir: dir, Catalog: newCatalog(), Adopt: true}, "missing"); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("adopt a missing package = %v, want does not exist", err)
	}
}

// TestPageAndModuleSameNameShareAlias proves a module and a page group may share
// a name: their Go import aliases differ and the project still compiles.
func TestPageAndModuleSameNameShareAlias(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "inertia")
	addModule(t, dir, "articles")
	addPage(t, dir, "articles", false)

	di := readFile(t, filepath.Join(dir, "internal/di/di.go"))
	for _, want := range []string{
		`"example.com/demo/internal/modules/articles"`,
		`articlespage "example.com/demo/internal/pages/articles"`,
		"loom.Provide(articles.NewService)",
		"loom.Provide(articlespage.NewPage)",
		"articlespagePage.Register(base)",
	} {
		if !strings.Contains(di, want) {
			t.Errorf("di.go is missing %q:\n%s", want, di)
		}
	}
	if !buildAndTestGeneratedProject(t, dir) {
		t.Skip("cannot resolve the generated project's dependencies (network/module cache unavailable)")
	}
}

// TestPageAliasAvoidsModuleNamedArticlespage proves the page import alias is
// allocated against the module package names, not blindly "<name>page".
func TestPageAliasAvoidsModuleNamedArticlespage(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "inertia")
	addModule(t, dir, "articlespage")
	addPage(t, dir, "articles", false)

	di := readFile(t, filepath.Join(dir, "internal/di/di.go"))
	// The page alias must not equal the module package name, so di.go cannot
	// have a duplicate import name.
	if strings.Contains(di, `articlespage "example.com/demo/internal/pages/articles"`) {
		t.Fatalf("page alias collides with the articlespage module:\n%s", di)
	}
	if !strings.Contains(di, `articlespage2 "example.com/demo/internal/pages/articles"`) {
		t.Fatalf("page alias is not the collision-free suffix:\n%s", di)
	}
	if !strings.Contains(di, "articlespage2Page.Register(base)") {
		t.Fatalf("page not mounted:\n%s", di)
	}
	if !buildAndTestGeneratedProject(t, dir) {
		t.Skip("cannot resolve the generated project's dependencies (network/module cache unavailable)")
	}
}

// TestUserEditedPageSurvivesLaterCapabilityAdd proves page files are seams: a
// later capability add re-renders the graph but never rewrites the page.
func TestUserEditedPageSurvivesLaterCapabilityAdd(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "inertia")
	addPage(t, dir, "articles", false)
	pageBefore := readFile(t, filepath.Join(dir, "internal/pages/articles/page.go"))
	componentPath := "web/src/pages/Articles/Index.tsx"
	editedComponent := readFile(t, filepath.Join(dir, componentPath)) + "\n// local edit\n"
	edited(t, dir, componentPath, editedComponent)
	edited(t, dir, "internal/pages/articles/page.go", pageBefore+"\n// local edit\n")

	add(t, dir, "redis")

	if got := readFile(t, filepath.Join(dir, "internal/pages/articles/page.go")); got != pageBefore+"\n// local edit\n" {
		t.Fatal("a later capability add rewrote the page handler")
	}
	if got := readFile(t, filepath.Join(dir, componentPath)); got != editedComponent {
		t.Fatal("a later capability add rewrote the page component")
	}
	di := readFile(t, filepath.Join(dir, "internal/di/di.go"))
	if !strings.Contains(di, "articlespagePage.Register(base)") {
		t.Fatalf("a later capability add dropped the page mount:\n%s", di)
	}
	gofmtCheck(t, dir)
}

// TestPageInjectsModuleServiceThroughLoom proves Module integration: adding a
// service parameter to NewPage lets the Loom graph inject the module's service.
func TestPageInjectsModuleServiceThroughLoom(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "inertia")
	addModule(t, dir, "articles")
	addPage(t, dir, "articles", false)

	// The project edits its page to depend on the module's service.
	page := `package articles

import (
	"net/http"

	"example.com/demo/internal/httpx"
	"example.com/demo/internal/inertiaapp"
	"example.com/demo/internal/modules/articles"
)

type Page struct {
	app     *inertiaapp.App
	service articles.Service
}

func NewPage(app *inertiaapp.App, service articles.Service) *Page {
	return &Page{app: app, service: service}
}

func (p *Page) Register(router *httpx.Router) {
	router.Get("/articles", p.Index)
}

func (p *Page) Index(w http.ResponseWriter, r *http.Request) {
	p.app.Render(w, r, "Articles/Index", inertiaapp.Props{"title": "Articles"})
}
`
	edited(t, dir, "internal/pages/articles/page.go", page)
	// Keep the original generated tests: adding a service must not break them.

	// Any later scaffold change regenerates the graph from the edited constructor.
	addPage(t, dir, "about", false)

	if !buildAndTestGeneratedProject(t, dir) {
		t.Skip("cannot resolve the generated project's dependencies (network/module cache unavailable)")
	}
}

func TestAddPageOnLegacyManifestWithoutPages(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "inertia")

	// An older manifest recorded capabilities but carried no pages field.
	manifest := mustLoad(t, dir)
	manifest.Pages = nil
	writeManifestFile(t, dir, manifest)

	addPage(t, dir, "about", false)
	manifest = mustLoad(t, dir)
	if !manifest.HasPage("about") {
		t.Fatalf("page about not recorded: %+v", manifest.Pages)
	}
	di := readFile(t, filepath.Join(dir, "internal/di/di.go"))
	if !strings.Contains(di, "aboutpagePage.Register(base)") {
		t.Fatalf("page about not mounted:\n%s", di)
	}
	gofmtCheck(t, dir)
}
