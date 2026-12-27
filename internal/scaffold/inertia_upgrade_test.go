package scaffold

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Xwudao/weld/internal/project"
)

func advisoryFor(advisories []Advisory, path string) (Advisory, bool) {
	for _, advisory := range advisories {
		if advisory.Path == path {
			return advisory, true
		}
	}
	return Advisory{}, false
}

func TestUpgradeInertiaExplicitVite(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "inertia")
	path := "internal/inertiaapp/app.go"
	current := readFile(t, filepath.Join(dir, path))
	weldWrote(t, dir, "inertia", path, strings.ReplaceAll(current, "WELD_VITE_ORIGIN", "OLD_ORIGIN"))
	downgrade(t, dir, "inertia", "0.1.0")
	if err := upgrade(t, dir, []string{"inertia"}, false).Apply(); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dir, path)); got != current || !strings.Contains(got, "WELD_VITE_ORIGIN") {
		t.Fatal("upgrade did not refresh Vite mode")
	}
}

func TestUpgradeInertiaSSRConfigPreservesProjectSettings(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "inertia")
	old := readFile(t, filepath.Join(dir, "config.yml"))
	custom := strings.Replace(old, "port: 0", "port: 15432", 1)
	edited(t, dir, "config.yml", custom)
	example := readFile(t, filepath.Join(dir, "config.example.yml"))
	before, _, ok := strings.Cut(example, "# weld:inertia:installed")
	if !ok {
		t.Fatal("missing inertia snippet")
	}
	_, after, ok := strings.Cut(example, "# weld:config:end")
	if !ok {
		t.Fatal("missing config region")
	}
	previous := before + "# weld:config:end" + after
	edited(t, dir, "config.example.yml", previous)
	weldWrote(t, dir, "inertia", "web/vite.config.ts", "// previous build-time options\n")
	downgrade(t, dir, "inertia", "0.2.0")
	result := upgrade(t, dir, []string{"inertia"}, false)
	if _, ok := advisoryFor(result.Advisories, "config.example.yml"); !ok {
		t.Fatal("expected advisory for missing example snippet")
	}
	if err := result.Apply(); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dir, "config.yml")); got != custom || !strings.Contains(got, "port: 15432") {
		t.Fatal("upgrade changed SSR settings")
	}
	if readFile(t, filepath.Join(dir, "config.example.yml")) != previous {
		t.Fatal("upgrade overwrote example settings")
	}
	if got := readFile(t, filepath.Join(dir, "web/vite.config.ts")); !strings.Contains(got, "ssr-server.ts") {
		t.Fatal("missing runtime listener configuration")
	}
}

func TestUpgradeInertiaManagedRenderer(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "inertia")
	const checker = "web/scripts/check-ssr-bundle.mjs"
	const server = "web/plugins/ssr-server.ts"
	weldWrote(t, dir, "inertia", checker, "// validation only\n")
	weldWrote(t, dir, "inertia", server, "// external only\n")
	downgrade(t, dir, "inertia", "0.3.0")
	downgrade(t, dir, "loom", "0.10.0")
	plan := upgrade(t, dir, []string{"loom", "inertia"}, false)
	if err := plan.Apply(); err != nil {
		t.Fatal(err)
	}
	for name, part := range map[string]string{checker: "internal/inertiassr/dist/", server: "Bun.serve", "internal/di/di.go": "OnStart: ssr.Start"} {
		if !strings.Contains(readFile(t, filepath.Join(dir, name)), part) {
			t.Errorf("%s missing %s", name, part)
		}
	}
}

func TestUpgradeInertiaNamedRoutesPreservesPageSeam(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "inertia")
	const home = "internal/pages/home/page.go"
	const router = "internal/httpx/router.go"
	custom := strings.Replace(readFile(t, filepath.Join(dir, home)), `, httpx.Name("home.index")`, "", 1)
	edited(t, dir, home, custom)
	current := readFile(t, filepath.Join(dir, router))
	weldWrote(t, dir, "http", router, current+"\n// old router\n")
	downgrade(t, dir, "http", "0.11.0")
	downgrade(t, dir, "inertia", "0.4.0")
	plan := upgrade(t, dir, []string{"http", "inertia"}, false)
	if err := plan.Apply(); err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(dir, router)) != current || readFile(t, filepath.Join(dir, home)) != custom {
		t.Fatal("upgrade missed router or rewrote home")
	}
}

func TestUpgradeInertiaViteProxyFollowsConfig(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "inertia")
	const vite = "web/vite.config.ts"
	weldWrote(t, dir, "inertia", vite, "// older proxy target\n")
	downgrade(t, dir, "inertia", "0.5.0")
	if err := upgrade(t, dir, []string{"inertia"}, false).Apply(); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, filepath.Join(dir, vite))
	for _, want := range []string{"WELD_DEV_BACKEND", "INERTIA_DEV_BACKEND"} {
		if !strings.Contains(got, want) {
			t.Errorf("upgraded vite config missing %q:\n%s", want, got)
		}
	}
}

func TestUpgradeInertiaMinifiesSSRBundle(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "inertia")
	const vite = "web/vite.config.ts"
	weldWrote(t, dir, "inertia", vite, "// older unminified SSR build\n")
	downgrade(t, dir, "inertia", "0.6.0")
	if err := upgrade(t, dir, []string{"inertia"}, false).Apply(); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dir, vite)); !strings.Contains(got, "env.isSsrBuild ? { minify: true }") {
		t.Fatalf("upgraded vite config does not minify the SSR bundle:\n%s", got)
	}
}

func TestUpgradeInertiaIsCurrent(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "inertia")
	addPage(t, dir, "articles", false)

	result := upgrade(t, dir, nil, false)
	if !result.UpToDate() {
		t.Fatalf("a fresh inertia project is not up to date: upgraded=%v ops=%d advisories=%v",
			result.Upgraded, len(result.Operations), result.Advisories)
	}
}

// TestUpgradeLegacyWebProjectStaysSPA proves upgrading a project scaffolded with
// the older web payload moves the capability forward without converting it to
// Inertia or rewriting the SPA mount.
func TestUpgradeLegacyWebProjectStaysSPA(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "web")
	downgrade(t, dir, "web", "0.5.0")

	result := upgrade(t, dir, []string{"web"}, false)
	if !result.Behind() {
		t.Fatalf("upgrade did not move web forward: %+v", result.Upgraded)
	}
	if err := result.Apply(); err != nil {
		t.Fatalf("apply: %v", err)
	}
	manifest := mustLoad(t, dir)
	if got, want := manifest.CapabilityVersion("web"), capabilityVersion(t, "web"); got != want {
		t.Fatalf("web version = %q, want %q", got, want)
	}
	if manifest.HasCapability("inertia") || len(manifest.Pages) != 0 {
		t.Fatalf("upgrading web installed inertia: capabilities=%+v pages=%+v", manifest.Capabilities, manifest.Pages)
	}
	for _, path := range []string{"internal/inertiaapp", "web/src/pages/Home", "web/inertia.html"} {
		if _, err := os.Stat(filepath.Join(dir, path)); !os.IsNotExist(err) {
			t.Errorf("upgrading web wrote %s", path)
		}
	}
	di := readFile(t, filepath.Join(dir, "internal/di/di.go"))
	if !strings.Contains(di, "web.Handler(httpserver.APIPrefix)") {
		t.Fatalf("the SPA mount changed:\n%s", di)
	}
	if strings.Contains(di, "inertiaapp") {
		t.Fatalf("di.go mentions inertia after upgrading web:\n%s", di)
	}
	gofmtCheck(t, dir)
}

// TestUpgradeInertiaEditedRuntimeIsAdvisory proves a project-edited Inertia
// runtime payload is not overwritten, is reported, and stays pending on the
// next check.
func TestUpgradeInertiaEditedRuntimeIsAdvisory(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "inertia")
	appPath := "internal/inertiaapp/app.go"
	// Stand in for the older payload: weld wrote old, then the project edited it.
	old := readFile(t, filepath.Join(dir, appPath)) + "\n// shipped in 0.0.1\n"
	weldWrote(t, dir, "inertia", appPath, old)
	editedContent := old + "\n// project edit\n"
	edited(t, dir, appPath, editedContent)
	downgrade(t, dir, "inertia", "0.0.1")

	result := upgrade(t, dir, []string{"inertia"}, false)
	advisory, ok := advisoryFor(result.Advisories, appPath)
	if !ok {
		t.Fatalf("advisories = %+v, want one for %s", result.Advisories, appPath)
	}
	if advisory.Role != project.RolePayload {
		t.Fatalf("advisory role = %q, want payload", advisory.Role)
	}
	if err := result.Apply(); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if got := readFile(t, filepath.Join(dir, appPath)); got != editedContent {
		t.Fatal("upgrade overwrote the edited Inertia runtime")
	}

	// The next upgrade at the same version re-reports the pending change.
	again := upgrade(t, dir, []string{"inertia"}, false)
	pending, ok := advisoryFor(again.Advisories, appPath)
	if !ok || !pending.Pending {
		t.Fatalf("advisories on second run = %+v, want a pending advisory for %s", again.Advisories, appPath)
	}
}

// TestUpgradeInertiaSeamsAreNeverRewritten proves the root document template,
// shared props, app.tsx, layout and page files stay project-owned across an
// upgrade, even when the capability version moves.
func TestUpgradeInertiaSeamsAreNeverRewritten(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "inertia")
	addPage(t, dir, "articles", false)

	seams := []string{
		"internal/inertiaapp/template/app.gohtml",
		"internal/inertiaapp/shared.go",
		"web/src/app.tsx",
		"web/src/layouts/DefaultLayout.tsx",
		"internal/pages/home/page.go",
		"internal/pages/articles/page.go",
		"web/src/pages/Articles/Index.tsx",
	}
	original := map[string]string{}
	for _, path := range seams {
		edit := "\n// project edit\n"
		if strings.HasSuffix(path, ".gohtml") {
			edit = "\n<!-- project edit -->\n"
		}
		content := readFile(t, filepath.Join(dir, path)) + edit
		edited(t, dir, path, content)
		original[path] = content
	}
	downgrade(t, dir, "inertia", "0.0.1")

	result := upgrade(t, dir, []string{"inertia"}, false)
	if !result.Behind() {
		t.Fatal("upgrade did not move inertia forward")
	}
	if err := result.Apply(); err != nil {
		t.Fatalf("apply: %v", err)
	}
	for _, path := range seams {
		if got := readFile(t, filepath.Join(dir, path)); got != original[path] {
			t.Errorf("upgrade rewrote seam %s", path)
		}
	}
	di := readFile(t, filepath.Join(dir, "internal/di/di.go"))
	for _, want := range []string{
		"web.Handler(httpserver.APIPrefix, inertiaApp.NotFoundHandler())",
		"homepagePage.Register(base)",
		"articlespagePage.Register(base)",
	} {
		if !strings.Contains(di, want) {
			t.Errorf("upgrade dropped %q from di.go:\n%s", want, di)
		}
	}
	gofmtCheck(t, dir)
}

// TestUpgradeLegacyLoomKeepsInertiaGraph proves bumping an older loom version
// regenerates the graph still mounting the Inertia handler and every page.
func TestUpgradeLegacyLoomKeepsInertiaGraph(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())
	add(t, dir, "inertia")
	addPage(t, dir, "articles", false)
	downgrade(t, dir, "loom", "0.9.0")

	result := upgrade(t, dir, []string{"loom"}, false)
	if !result.Behind() {
		t.Fatal("upgrade did not move loom forward")
	}
	if err := result.Apply(); err != nil {
		t.Fatalf("apply: %v", err)
	}
	manifest := mustLoad(t, dir)
	if got, want := manifest.CapabilityVersion("loom"), capabilityVersion(t, "loom"); got != want {
		t.Fatalf("loom version = %q, want %q", got, want)
	}
	di := readFile(t, filepath.Join(dir, "internal/di/di.go"))
	for _, want := range []string{
		"loom.Provide(inertiaapp.NewShared)",
		"loom.Provide(inertiaapp.New)",
		"homepagePage.Register(base)",
		"articlespagePage.Register(base)",
		"web.Handler(httpserver.APIPrefix, inertiaApp.NotFoundHandler())",
	} {
		if !strings.Contains(di, want) {
			t.Errorf("upgraded di.go is missing %q:\n%s", want, di)
		}
	}
	gofmtCheck(t, dir)
}
