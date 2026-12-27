package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newCLIProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if _, err := run(t, "new", "demo", "--module", "example.com/demo", "--dir", root); err != nil {
		t.Fatalf("new: %v", err)
	}
	return filepath.Join(root, "demo")
}

func TestAddInertiaExclusiveCLI(t *testing.T) {
	t.Run("web then inertia", func(t *testing.T) {
		dir := newCLIProject(t)
		if _, err := run(t, "add", "web", "--with-dependencies", "--dir", dir); err != nil {
			t.Fatalf("add web: %v", err)
		}
		manifestBefore, err := os.ReadFile(filepath.Join(dir, "weld.json"))
		if err != nil {
			t.Fatal(err)
		}
		_, err = run(t, "add", "inertia", "--with-dependencies", "--dir", dir)
		if err == nil {
			t.Fatal("add inertia after web succeeded")
		}
		// main prints errors as "weld: <err>"; the message must stay exactly this.
		if got, want := "weld: "+err.Error(), `weld: cannot add "inertia": frontend capability "web" is already installed`; got != want {
			t.Fatalf("error = %q, want %q", got, want)
		}
		after, readErr := os.ReadFile(filepath.Join(dir, "weld.json"))
		if readErr != nil {
			t.Fatal(readErr)
		}
		if string(after) != string(manifestBefore) {
			t.Fatal("the refused add changed weld.json")
		}
		if _, statErr := os.Stat(filepath.Join(dir, "internal", "inertiaapp")); !os.IsNotExist(statErr) {
			t.Fatal("the refused add wrote internal/inertiaapp")
		}
		// A dry run reports the same conflict instead of pretending to plan it.
		if _, dryErr := run(t, "add", "inertia", "--with-dependencies", "--dry-run", "--dir", dir); dryErr == nil || !strings.Contains(dryErr.Error(), `frontend capability "web" is already installed`) {
			t.Fatalf("dry-run error = %v, want the same conflict", dryErr)
		}
	})

	t.Run("inertia then web", func(t *testing.T) {
		dir := newCLIProject(t)
		if _, err := run(t, "add", "inertia", "--with-dependencies", "--dir", dir); err != nil {
			t.Fatalf("add inertia: %v", err)
		}
		_, err := run(t, "add", "web", "--with-dependencies", "--dir", dir)
		if err == nil {
			t.Fatal("add web after inertia succeeded")
		}
		if got, want := "weld: "+err.Error(), `weld: cannot add "web": frontend capability "inertia" is already installed`; got != want {
			t.Fatalf("error = %q, want %q", got, want)
		}
		if _, statErr := os.Stat(filepath.Join(dir, "web", "index.html")); !os.IsNotExist(statErr) {
			t.Fatal("the refused add wrote the SPA shell")
		}
	})

	t.Run("same request", func(t *testing.T) {
		dir := newCLIProject(t)
		if _, err := run(t, "add", "web", "inertia", "--with-dependencies", "--dir", dir); err == nil || !strings.Contains(err.Error(), "frontend") {
			t.Fatalf("add web inertia error = %v, want an exclusive-group conflict", err)
		}
		if _, statErr := os.Stat(filepath.Join(dir, "web")); !os.IsNotExist(statErr) {
			t.Fatal("the refused add wrote web/")
		}
		if _, statErr := os.Stat(filepath.Join(dir, "internal", "pages")); !os.IsNotExist(statErr) {
			t.Fatal("the refused add wrote internal/pages")
		}
	})
}

func TestInertiaHomeAndBuildDryRun(t *testing.T) {
	dir := newCLIProject(t)
	for _, dry := range []bool{true, false} {
		args := []string{"add", "page", "home", "--with-dependencies", "--dir", dir}
		if dry {
			args = append(args, "--dry-run")
		}
		out, err := run(t, args...)
		if err != nil || strings.Count(out, "internal/pages/home/page.go") != 1 {
			t.Fatalf("home: %v: %s", err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "weld.yml"), []byte("hooks:\n  build:\n    pre:\n      - run: 'exit 1'\n    post:\n      - run: 'exit 2'\n"), 0644); err != nil {
		t.Fatal(err)
	}
	out, err := run(t, "build", "--dry-run", "--dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []string{"build.pre", "run typecheck", "run build:ssr", "embed internal/inertiassr/dist/app.js", "go build", "build.post"} {
		if !strings.Contains(out, step) {
			t.Fatalf("no %s in %s", step, out)
		}
	}
	for _, file := range []string{"web/node_modules", "bin", "internal/inertiassr/dist/app.js"} {
		if _, err := os.Stat(filepath.Join(dir, file)); !os.IsNotExist(err) {
			t.Fatalf("dry-run wrote %s", file)
		}
	}
}

func TestAddPageCommandFlow(t *testing.T) {
	dir := newCLIProject(t)

	// Without inertia the command fails and points at --with-dependencies.
	_, err := run(t, "add", "page", "articles", "--dir", dir)
	if err == nil {
		t.Fatal("add page without inertia succeeded")
	}
	if got := "weld: " + err.Error(); !strings.HasPrefix(got, `weld: page "articles" requires capability "inertia"`) {
		t.Fatalf("error = %q", got)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "internal", "pages")); !os.IsNotExist(statErr) {
		t.Fatal("a refused add page wrote internal/pages")
	}

	// --dry-run plans the dependency chain and the page without writing.
	out, err := run(t, "add", "page", "articles", "--with-dependencies", "--dry-run", "--dir", dir)
	if err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	if !strings.Contains(out, "dry run") || !strings.Contains(out, "internal/pages/articles/page.go") {
		t.Fatalf("dry-run output = %q", out)
	}
	for _, path := range []string{"internal/pages/articles", "internal/inertiaapp", "web"} {
		if _, statErr := os.Stat(filepath.Join(dir, path)); !os.IsNotExist(statErr) {
			t.Fatalf("dry run wrote %s", path)
		}
	}

	// With dependencies the same command installs inertia and the page.
	out, err = run(t, "add", "page", "articles", "--with-dependencies", "--dir", dir)
	if err != nil {
		t.Fatalf("add page: %v", err)
	}
	if !strings.Contains(out, "internal/pages/articles/page.go") || !strings.Contains(out, "web/src/pages/Articles/Index.tsx") {
		t.Fatalf("add page output = %q", out)
	}
	for _, path := range []string{
		"internal/pages/articles/page.go",
		"web/src/pages/Articles/Index.tsx",
		"internal/inertiaapp/app.go",
	} {
		if _, statErr := os.Stat(filepath.Join(dir, filepath.FromSlash(path))); statErr != nil {
			t.Errorf("expected %s: %v", path, statErr)
		}
	}

	// Repeating reports already installed.
	out, err = run(t, "add", "page", "articles", "--with-dependencies", "--dir", dir)
	if err != nil {
		t.Fatalf("repeat add page: %v", err)
	}
	if !strings.Contains(out, "already installed") {
		t.Fatalf("repeat output = %q", out)
	}

	// Invalid names and missing arguments are rejected.
	for _, args := range [][]string{
		{"add", "page", "Articles", "--dir", dir},
		{"add", "page", "../evil", "--dir", dir},
		{"add", "page", "api", "--dir", dir},
		{"add", "page", "--dir", dir},
	} {
		if _, err := run(t, args...); err == nil {
			t.Errorf("%v succeeded, want an error", args)
		}
	}

	// The page has no --with-dependencies gate once inertia is installed.
	out, err = run(t, "add", "page", "about", "--dir", dir)
	if err != nil {
		t.Fatalf("add page about: %v", err)
	}
	if !strings.Contains(out, "internal/pages/about/page.go") {
		t.Fatalf("add page about output = %q", out)
	}

	// list reports the recorded page groups.
	listOut, err := run(t, "list", "--dir", dir)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(listOut, "Pages in demo") || !strings.Contains(listOut, "articles") || !strings.Contains(listOut, "about") || !strings.Contains(listOut, "home") {
		t.Fatalf("list does not report the pages: %q", listOut)
	}
}

func TestAddPageAdoptCLI(t *testing.T) {
	dir := newCLIProject(t)
	if _, err := run(t, "add", "inertia", "--with-dependencies", "--dir", dir); err != nil {
		t.Fatalf("add inertia: %v", err)
	}
	pageDir := filepath.Join(dir, "internal", "pages", "blog")
	if err := os.MkdirAll(pageDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := `package blog

import (
	"net/http"

	"example.com/demo/internal/httpx"
	"example.com/demo/internal/inertiaapp"
)

type Page struct{ app *inertiaapp.App }

func NewPage(app *inertiaapp.App) *Page { return &Page{app: app} }

func (p *Page) Register(router *httpx.Router) { router.Get("/blog", p.Index) }

func (p *Page) Index(w http.ResponseWriter, r *http.Request) {
	p.app.Render(w, r, "Blog/Index", inertiaapp.Props{"title": "Blog"})
}
`
	if err := os.WriteFile(filepath.Join(pageDir, "page.go"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := run(t, "add", "page", "blog", "--dir", dir); err == nil || !strings.Contains(err.Error(), "--adopt") {
		t.Fatalf("plain add over hand-written package = %v, want a conflict naming --adopt", err)
	}
	if _, err := run(t, "add", "page", "blog", "--adopt", "--dir", dir); err != nil {
		t.Fatalf("add page --adopt: %v", err)
	}
	after, err := os.ReadFile(filepath.Join(pageDir, "page.go"))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != content {
		t.Fatal("adopt overwrote the hand-written page")
	}
}

func TestSkillsMentionsInertiaPagesAndNotSPA(t *testing.T) {
	dir := newCLIProject(t)
	if _, err := run(t, "add", "inertia", "--with-dependencies", "--dir", dir); err != nil {
		t.Fatalf("add inertia: %v", err)
	}
	if _, err := run(t, "add", "page", "articles", "--dir", dir); err != nil {
		t.Fatalf("add page: %v", err)
	}
	if _, err := run(t, "skills", "--dir", dir); err != nil {
		t.Fatalf("skills: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(dir, ".agents", "skills", "weld", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, want := range []string{
		"Inertia and web are mutually exclusive",
		"`weld add page <name>`",
		"Inertia page groups",
		"internal/pages/articles",
		"web/src/pages/Articles/",
		"INERTIA_SSR_URL",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("skill file is missing %q", want)
		}
	}
	// SPA-only guidance must not leak into an Inertia project.
	for _, unwanted := range []string{
		"`web/`, built into `internal/web` and served by **http** on `/`",
		"precompressed `.br`",
		"index.html` shell",
	} {
		if strings.Contains(text, unwanted) {
			t.Errorf("skill file contains SPA-only guidance %q", unwanted)
		}
	}
}
