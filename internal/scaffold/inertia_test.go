package scaffold

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Xwudao/weld/internal/project"
)

// TestAddInertiaRequiresDependenciesByDefault proves `weld add inertia` does
// not silently install config/loom/http and writes nothing when refused.
func TestAddInertiaRequiresDependenciesByDefault(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	manifestBefore := readFile(t, filepath.Join(dir, project.ManifestName))

	_, err := Add(Request{Dir: dir, Catalog: newCatalog()}, "inertia")
	if err == nil {
		t.Fatal("Add inertia without WithDependencies succeeded, want a missing-requirements error")
	}
	missing, ok := err.(*MissingRequirementsError)
	if !ok {
		t.Fatalf("error = %T %v, want *MissingRequirementsError", err, err)
	}
	if !strings.Contains(strings.Join(missing.Missing, ","), "http") {
		t.Fatalf("missing = %v, want http among the requirements", missing.Missing)
	}
	if got := readFile(t, filepath.Join(dir, project.ManifestName)); got != manifestBefore {
		t.Fatal("a refused add changed weld.json")
	}
	for _, path := range []string{"internal/inertiaapp", "web", "internal/pages"} {
		if _, statErr := os.Stat(filepath.Join(dir, path)); !os.IsNotExist(statErr) {
			t.Errorf("a refused add wrote %s", path)
		}
	}
}

// TestAddInertiaInstallsRuntimePagesAndFrontend checks the shape of a project
// with the inertia capability: Go runtime, web handler, shipped home page and
// the React/Vite frontend, wired through the Loom graph.
func TestAddInertiaInstallsRuntimePagesAndFrontend(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())

	result := add(t, dir, "inertia")
	if got, want := strings.Join(result.Installed, ","), "config,loom,http,inertia"; got != want {
		t.Fatalf("installed = %q, want %q", got, want)
	}
	for _, path := range []string{
		// Go runtime and its root document seam
		"internal/inertiaapp/app.go",
		"internal/inertiaapp/render.go",
		"internal/inertiaapp/notfound.go",
		"internal/inertiaapp/shared.go",
		"internal/inertiaapp/render_test.go",
		"internal/inertiaapp/template/app.gohtml",
		// embedded asset handler and its manifest
		"internal/web/web.go",
		"internal/web/assets.go",
		"internal/web/manifest.go",
		"internal/web/web_test.go",
		"internal/web/dist/.gitkeep",
		// shipped home page group
		"internal/pages/home/page.go",
		"internal/pages/home/page_test.go",
		// frontend
		"web/package.json",
		"web/vite.config.ts",
		"web/tsconfig.json",
		"web/inertia.html",
		"web/src/app.tsx",
		"web/src/layouts/DefaultLayout.tsx",
		"web/src/pages/Home/Index.tsx",
		"web/src/pages/NotFound.tsx",
		"web/src/pages/Error.tsx",
		"web/scripts/check-ssr-bundle.mjs",
		"web/plugins/ssr-server.ts",
		"internal/config/inertia.go",
	} {
		if _, err := os.Stat(filepath.Join(dir, path)); err != nil {
			t.Errorf("expected %s: %v", path, err)
		}
	}
	for _, path := range []string{"config.yml", "config.example.yml"} {
		data := readFile(t, filepath.Join(dir, path))
		if strings.Count(data, "inertia:\n") != 1 || !strings.Contains(data, "port: 0") {
			t.Errorf("%s: missing or repeated SSR configuration", path)
		}
	}
	vite := readFile(t, filepath.Join(dir, "web/vite.config.ts"))
	for _, want := range []string{"WELD_DEV_BACKEND", "INERTIA_DEV_BACKEND", "devPageProxy(backendTarget)", "env.isSsrBuild ? { minify: true }"} {
		if !strings.Contains(vite, want) {
			t.Errorf("vite.config.ts is missing %q:\n%s", want, vite)
		}
	}
	// The classic SPA shell is not part of an Inertia project: Go owns the
	// document, so index.html and main.tsx would be a second, wrong shell.
	for _, path := range []string{"web/index.html", "web/src/main.tsx", "internal/httpserver/web_route.go"} {
		if _, err := os.Stat(filepath.Join(dir, path)); !os.IsNotExist(err) {
			t.Errorf("inertia project has SPA file %s", path)
		}
	}

	di := readFile(t, filepath.Join(dir, "internal/di/di.go"))
	for _, want := range []string{
		"loom.Provide(inertiassr.New)",
		"OnStart: ssr.Start, OnStop: ssr.Stop",
		"loom.Provide(inertiaapp.NewShared)",
		"loom.Provide(inertiaapp.New)",
		"loom.Provide(homepage.NewPage)",
		"web.Handler(httpserver.APIPrefix, inertiaApp.NotFoundHandler())",
		"homepagePage.Register(base)",
	} {
		if !strings.Contains(di, want) {
			t.Errorf("di.go is missing %q:\n%s", want, di)
		}
	}
	if strings.Contains(di, "web.Handler(httpserver.APIPrefix)\n") {
		t.Error("di.go still mounts the SPA-only web.Handler signature")
	}

	manifest := mustLoad(t, dir)
	if !manifest.HasCapability("inertia") {
		t.Fatalf("inertia not recorded: %+v", manifest.Capabilities)
	}
	if !manifest.HasPage("home") || manifest.PageVersion("home") != "0.2.0" {
		t.Fatalf("shipped home page not recorded: %+v", manifest.Pages)
	}
	if got := manifest.FrontendKind(); got != project.FrontendInertia {
		t.Fatalf("FrontendKind = %v, want FrontendInertia", got)
	}
	if len(manifest.Drift(dir)) != 0 {
		t.Fatalf("drift after add inertia: %+v", manifest.Drift(dir))
	}
	gofmtCheck(t, dir)
}

// TestAddInertiaGeneratedProjectBuildsAndTests runs the generated project's own
// tests (Go runtime, web handler, home page, DI graph) with httptest only.
func TestAddInertiaGeneratedProjectBuildsAndTests(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "inertia")
	if !buildAndTestGeneratedProject(t, dir) {
		t.Skip("cannot resolve the generated project's dependencies (network/module cache unavailable)")
	}
}

func TestAddInertiaAfterWebIsRefused(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "web")
	manifestBefore := readFile(t, filepath.Join(dir, project.ManifestName))
	makefileBefore := readFile(t, filepath.Join(dir, "Makefile"))
	goModBefore := readFile(t, filepath.Join(dir, "go.mod"))

	_, err := Add(Request{Dir: dir, Catalog: newCatalog(), WithDependencies: true}, "inertia")
	if err == nil {
		t.Fatal("Add inertia after web succeeded, want an exclusive-group error")
	}
	for _, want := range []string{`cannot add "inertia"`, `frontend capability "web" is already installed`} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %v, want it to contain %q", err, want)
		}
	}

	if got := readFile(t, filepath.Join(dir, project.ManifestName)); got != manifestBefore {
		t.Fatal("the refusal changed weld.json")
	}
	if got := readFile(t, filepath.Join(dir, "Makefile")); got != makefileBefore {
		t.Fatal("the refusal changed the Makefile")
	}
	if got := readFile(t, filepath.Join(dir, "go.mod")); got != goModBefore {
		t.Fatal("the refusal changed go.mod")
	}
	for _, path := range []string{"internal/inertiaapp", "internal/pages", "web/src/pages"} {
		if _, statErr := os.Stat(filepath.Join(dir, path)); !os.IsNotExist(statErr) {
			t.Errorf("the refusal wrote %s", path)
		}
	}
	if !mustLoad(t, dir).HasCapability("web") || mustLoad(t, dir).HasCapability("inertia") {
		t.Fatal("the manifest no longer records exactly the web capability")
	}
}

func TestAddWebAfterInertiaIsRefused(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "inertia")
	manifestBefore := readFile(t, filepath.Join(dir, project.ManifestName))
	appBefore := readFile(t, filepath.Join(dir, "internal/inertiaapp/app.go"))

	_, err := Add(Request{Dir: dir, Catalog: newCatalog(), WithDependencies: true}, "web")
	if err == nil {
		t.Fatal("Add web after inertia succeeded, want an exclusive-group error")
	}
	for _, want := range []string{`cannot add "web"`, `frontend capability "inertia" is already installed`} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %v, want it to contain %q", err, want)
		}
	}
	if got := readFile(t, filepath.Join(dir, project.ManifestName)); got != manifestBefore {
		t.Fatal("the refusal changed weld.json")
	}
	if got := readFile(t, filepath.Join(dir, "internal/inertiaapp/app.go")); got != appBefore {
		t.Fatal("the refusal rewrote the Inertia runtime")
	}
	for _, path := range []string{"web/index.html", "web/src/main.tsx"} {
		if _, statErr := os.Stat(filepath.Join(dir, path)); !os.IsNotExist(statErr) {
			t.Errorf("the refusal wrote %s", path)
		}
	}
}

// TestAddWebAndInertiaInOneRequestIsRefused covers both request orders: the
// conflict is detected while planning, before anything is written.
func TestAddWebAndInertiaInOneRequestIsRefused(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		names  []string
		second string
	}{
		{names: []string{"web", "inertia"}, second: "inertia"},
		{names: []string{"inertia", "web"}, second: "web"},
	} {
		t.Run(strings.Join(tc.names, "+"), func(t *testing.T) {
			t.Parallel()
			dir := create(t, t.TempDir())
			manifestBefore := readFile(t, filepath.Join(dir, project.ManifestName))

			_, err := Add(Request{Dir: dir, Catalog: newCatalog(), WithDependencies: true}, tc.names...)
			if err == nil {
				t.Fatalf("Add %v succeeded, want an exclusive-group error", tc.names)
			}
			for _, want := range []string{`cannot add "` + tc.second + `"`, "frontend"} {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("error = %v, want it to contain %q", err, want)
				}
			}
			if got := readFile(t, filepath.Join(dir, project.ManifestName)); got != manifestBefore {
				t.Fatal("the refusal changed weld.json")
			}
			for _, path := range []string{"web", "internal/inertiaapp", "internal/pages", "internal/modules"} {
				if _, statErr := os.Stat(filepath.Join(dir, path)); !os.IsNotExist(statErr) {
					t.Errorf("the refusal wrote %s", path)
				}
			}
		})
	}
}

func TestAddInertiaIsIdempotent(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "inertia")
	manifestBefore := readFile(t, filepath.Join(dir, project.ManifestName))

	result, err := Add(Request{Dir: dir, Catalog: newCatalog(), WithDependencies: true}, "inertia")
	if err != nil {
		t.Fatalf("Add inertia again: %v", err)
	}
	if len(result.Installed) != 0 {
		t.Fatalf("installed = %v, want nothing", result.Installed)
	}
	if len(result.Operations) != 0 {
		t.Fatalf("repeated add planned %d operations", len(result.Operations))
	}
	if !strings.Contains(strings.Join(result.Notes, "\n"), "already installed") {
		t.Fatalf("notes = %v, want an already-installed note", result.Notes)
	}
	if got := readFile(t, filepath.Join(dir, project.ManifestName)); got != manifestBefore {
		t.Fatal("repeated add changed weld.json")
	}
}

// TestInertiaConflictsWithLegacyWebManifest proves an old manifest that recorded
// web before exclusiveGroup existed still conflicts: the group is read from the
// catalog, not from the manifest.
func TestInertiaConflictsWithLegacyWebManifest(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "web")
	downgrade(t, dir, "web", "0.5.0")
	manifestBefore := readFile(t, filepath.Join(dir, project.ManifestName))

	_, err := Add(Request{Dir: dir, Catalog: newCatalog(), WithDependencies: true}, "inertia")
	if err == nil {
		t.Fatal("Add inertia on a legacy web manifest succeeded, want a conflict")
	}
	if !strings.Contains(err.Error(), `frontend capability "web" is already installed`) {
		t.Fatalf("error = %v, want the installed-web conflict", err)
	}
	if got := readFile(t, filepath.Join(dir, project.ManifestName)); got != manifestBefore {
		t.Fatal("the refusal changed weld.json")
	}
}

// TestExclusiveGroupLeavesUnrelatedCapabilitiesAlone proves the check is scoped
// to the group: installing another capability beside inertia keeps working.
func TestExclusiveGroupLeavesUnrelatedCapabilitiesAlone(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "inertia")

	add(t, dir, "redis")
	manifest := mustLoad(t, dir)
	if !manifest.HasCapability("inertia") || !manifest.HasCapability("redis") || manifest.HasCapability("web") {
		t.Fatalf("capabilities after redis = %+v", manifest.Capabilities)
	}
	di := readFile(t, filepath.Join(dir, "internal/di/di.go"))
	if !strings.Contains(di, "web.Handler(httpserver.APIPrefix, inertiaApp.NotFoundHandler())") {
		t.Fatalf("adding redis dropped the Inertia mount:\n%s", di)
	}
	gofmtCheck(t, dir)
}

func TestModuleAndInertiaWireBothWays(t *testing.T) {
	t.Parallel()
	for _, order := range [][]string{{"articles", "inertia"}, {"inertia", "articles"}} {
		t.Run(strings.Join(order, "+"), func(t *testing.T) {
			t.Parallel()
			dir := create(t, t.TempDir())
			for _, name := range order {
				if name == "articles" {
					addModule(t, dir, name)
					continue
				}
				add(t, dir, name)
			}
			di := readFile(t, filepath.Join(dir, "internal/di/di.go"))
			for _, want := range []string{
				"loom.Provide(articles.NewService)",
				"loom.Provide(homepage.NewPage)",
				"web.Handler(httpserver.APIPrefix, inertiaApp.NotFoundHandler())",
				"articles.Register(base.Group(httpserver.ModulePrefix(articles.Name)), articlesService)",
				"homepagePage.Register(base)",
			} {
				if !strings.Contains(di, want) {
					t.Errorf("di.go is missing %q:\n%s", want, di)
				}
			}
			manifest := mustLoad(t, dir)
			if !manifest.HasModule("articles") || !manifest.HasPage("home") {
				t.Fatalf("manifest = %+v", manifest)
			}
			gofmtCheck(t, dir)
		})
	}
}

// TestAddInertiaRollsBackWhenVerificationFails proves a plan that writes the
// Inertia runtime and fails its post-write check leaves no partial project.
func TestAddInertiaRollsBackWhenVerificationFails(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	manifestBefore := readFile(t, filepath.Join(dir, project.ManifestName))

	result, err := Add(Request{Dir: dir, Catalog: newCatalog(), WithDependencies: true}, "inertia")
	if err != nil {
		t.Fatalf("Add inertia: %v", err)
	}
	result.Operations = append(result.Operations,
		project.Operation{Path: "internal/broken/broken.go", Content: []byte("package broken\n\nfunc broken() { undefinedSymbol() }\n")})
	result.Verify = []string{"build", "./..."}
	if err := result.Apply(); err == nil {
		t.Fatal("Apply kept a plan that introduced a compile error")
	}
	if got := readFile(t, filepath.Join(dir, project.ManifestName)); got != manifestBefore {
		t.Fatal("rollback did not restore weld.json")
	}
	for _, path := range []string{
		"internal/inertiaapp",
		"internal/pages/home",
		"web/package.json",
		"web/src/app.tsx",
		"internal/broken/broken.go",
	} {
		if _, statErr := os.Stat(filepath.Join(dir, path)); !os.IsNotExist(statErr) {
			t.Errorf("rollback left %s behind", path)
		}
	}
}
