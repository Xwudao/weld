package skills

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Xwudao/weld/internal/project"
	"github.com/Xwudao/weld/internal/template"
)

// fakeCatalog supplies descriptions for capabilities a test declares, so a
// future capability can be exercised without adding it to the embedded
// template module.
type fakeCatalog struct {
	caps map[string]*template.Capability
}

func (f fakeCatalog) Get(name string) (*template.Capability, error) {
	capability, ok := f.caps[name]
	if !ok {
		return nil, fmt.Errorf("capability %q not found", name)
	}
	return capability, nil
}

func ref(name string) project.CapabilityRef {
	return project.CapabilityRef{Name: name, Version: "0.1.0"}
}

func manifest(caps ...string) *project.Manifest {
	m := project.NewManifest("demo", "example.com/demo", "0.1.0")
	m.Base = ref("base")
	for _, name := range caps {
		m.Capabilities = append(m.Capabilities, ref(name))
	}
	return m
}

func TestRenderDescribesInstalledCapabilities(t *testing.T) {
	body, err := Render(manifest("config", "http", "db", "redis"), template.Load())
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	text := string(body)
	for _, want := range []string{
		"name: weld",
		"# weld project skill: demo",
		"example.com/demo",
		"**base** v0.1.0",
		"**config** v0.1.0",
		"**http** v0.1.0",
		"**db** v0.1.0",
		"**redis** v0.1.0",
		"## Installed is not the same as wired",
		"## Generated and editable files",
		"## Regenerating this skill",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("rendered skill is missing %q", want)
		}
	}
	// A capability that is not installed is not claimed to be installed.
	if strings.Contains(text, "**loom**") {
		t.Error("rendered skill claims loom is installed when it is not")
	}
}

// TestRenderInertiaDescribesManagedSSRAndGeneratedRoutes proves an agent learns
// how the embedded renderer is built, supervised, falls back, and how the dev
// proxy and named page routes are refreshed, without guessing from payloads.
func TestRenderInertiaDescribesManagedSSRAndGeneratedRoutes(t *testing.T) {
	body, err := Render(manifest("config", "loom", "http", "inertia"), template.Load())
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	text := string(body)
	for _, want := range []string{
		"**inertia** v0.1.0",
		"mutually exclusive",
		"`weld build` minifies, verifies and embeds the single-file SSR bundle",
		"`internal/inertiassr/dist/app.js`",
		"`inertia.ssr.enabled`",
		"supervise Bun on an automatic loopback port",
		"falling back to CSR while SSR is unavailable",
		"`mode: external`",
		"`INERTIA_SSR_URL` forces external SSR",
		"`web/src/routes.ts`",
		"`weld routes generate`",
		"`/__inertia_ssr`",
		"`WELD_DEV_BACKEND`",
		"the dev proxy follows the Go port",
		"`weld add page <name> --crud`",
		"`internal/inertiaapp/shared.go`",
		"`internal/inertiaapp/template/app.gohtml`",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("inertia skill is missing %q:\n%s", want, text)
		}
	}
}

// The creation workflow must be taught before the first module exists, not
// hidden in the list of modules that an agent might otherwise create by hand.
func TestRenderTeachesScaffoldFirstWithoutInstalledModules(t *testing.T) {
	body, err := Render(manifest("loom", "http"), template.Load())
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, want := range []string{
		"## Use weld commands, do not hand-write scaffolds",
		"Always create business modules with `weld add module <name>` first",
		"do not hand-edit the manifest",
		"`weld add command <name>`",
		"`weld add enum <name> <value>...`",
		"`weld add seeder <name>`",
		"`weld add crud <name> [field:type...]`",
		"`weld add middleware <name>`",
		"`weld add listener <name>`",
		"`weld db create <name>`",
		"--dry-run",
		"weld explain <capability>",
		"## Wiring rules",
		"NewProjectRoutes",
		"NewAppDependencies",
		"never change hashes",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("skill missing %q", want)
		}
	}
	// The rule comes first: an agent that stops reading early still meets it.
	if strings.Index(text, "## Use weld commands") > strings.Index(text, "## Installed capabilities") {
		t.Error("the scaffold section comes after the capability list")
	}
	// The description is what an agent matches a coding task against.
	if !strings.Contains(text, "description: Use before writing or changing code") {
		t.Error("the frontmatter description does not trigger on coding tasks")
	}
}

// A row's follow-up names the capability's own files only when the capability
// is installed; otherwise the row says what is missing and does not suggest
// installing it silently.
func TestRenderScaffoldTableFollowsInstalledCapabilities(t *testing.T) {
	body, err := Render(manifest("loom", "http", "events"), template.Load())
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, want := range []string{
		"| HTTP middleware | `weld add middleware <name>` | add the printed `middleware.<Name>()` line",
		"| event type and listener | `weld add listener <name>` | add the printed `events.On(...)` line",
		"| scheduled job | `weld add job <name> --schedule \"0 3 * * *\"` | needs `cron`, not installed yet: add `--with-dependencies` only if the user wants it |",
		"| database table with list/get/create/update/delete routes | `weld add crud <name> [field:type...]` | needs `db`, not installed yet",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("scaffold table missing %q", want)
		}
	}
	if strings.Contains(text, "internal/di/cron_jobs.go") {
		t.Error("a project without cron is pointed at the cron_jobs.go seam")
	}
}

func TestRenderIsDeterministicAndOrderIndependent(t *testing.T) {
	first, err := Render(manifest("db", "redis"), template.Load())
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	second, err := Render(manifest("db", "redis"), template.Load())
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !bytes.Equal(first, second) {
		t.Fatal("Render is not deterministic")
	}
	reordered, err := Render(manifest("redis", "db"), template.Load())
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !bytes.Equal(first, reordered) {
		t.Fatal("Render depends on capability install order")
	}
}

func TestRenderListsManagedFilesSorted(t *testing.T) {
	m := manifest("http")
	m.Files = []project.ManagedFile{
		{Path: "internal/httpserver/server.go", Capability: "http"},
		{Path: "go.mod", Capability: "base"},
		{Path: "internal/httpserver/handler.go", Capability: "http"},
		{Path: "main.go", Capability: "base"},
	}
	body, err := Render(m, template.Load())
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	text := string(body)
	if !strings.Contains(text, "### Files weld manages in this project") {
		t.Fatalf("managed file index missing:\n%s", text)
	}
	order := []string{"`go.mod`", "`internal/httpserver/handler.go`", "`internal/httpserver/server.go`", "`main.go`"}
	previous := -1
	for _, path := range order {
		at := strings.Index(text, path)
		if at < 0 {
			t.Fatalf("managed file %s missing:\n%s", path, text)
		}
		if at < previous {
			t.Fatalf("managed file paths are not sorted:\n%s", text)
		}
		previous = at
	}
}

func TestRenderLoomSeams(t *testing.T) {
	body, err := Render(manifest("config", "http", "loom", "redis"), template.Load())
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	text := string(body)
	for _, want := range []string{
		"`internal/di/di.go`, `internal/di/di_test.go` and `internal/di/loom_gen.go`",
		"`internal/di/http_routes.go`",
		"`internal/di/app_provider.go`",
		"`internal/di/redis_provider.go`",
		"Unused DB, Redis, mail, storage and event providers are pruned",
		"HTTP server graph exists only",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("loom skill is missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "`internal/httpserver/api_route.go`") {
		t.Error("api_route.go is not a stable seam when loom is installed")
	}
}

func TestRenderHTTPSharesTheToolkitAndMiddlewareSeam(t *testing.T) {
	body, err := Render(manifest("config", "http"), template.Load())
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	text := string(body)
	for _, want := range []string{
		"internal/httpx",
		"{code,msg,data}",
		"internal/httpserver/middleware.go",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("http skill is missing %q:\n%s", want, text)
		}
	}
}

func TestRenderWithoutHTTPDoesNotClaimTheMiddlewareSeam(t *testing.T) {
	body, err := Render(manifest("db"), template.Load())
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if strings.Contains(string(body), "internal/httpserver/middleware.go") {
		t.Fatalf("a project without http claims the middleware seam:\n%s", body)
	}
}

func TestRenderWithoutAPIDoesNotClaimTheAPIService(t *testing.T) {
	body, err := Render(manifest("http"), template.Load())
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if strings.Contains(string(body), "in-memory") {
		t.Fatalf("an http-only project claims an in-memory API:\n%s", body)
	}
}

func TestRenderUnknownCapabilityUsesCatalogSummary(t *testing.T) {
	catalog := fakeCatalog{caps: map[string]*template.Capability{
		"metrics": {Name: "metrics", Version: "0.1.0", Summary: "Prometheus metrics and a /metrics route."},
	}}
	body, err := Render(manifest("metrics"), catalog)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !strings.Contains(string(body), "Prometheus metrics and a /metrics route.") {
		t.Fatalf("future capability summary missing:\n%s", body)
	}
}

func TestRenderUnknownCapabilityWithoutDescriptionDoesNotLie(t *testing.T) {
	body, err := Render(manifest("mystery"), template.Load())
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	text := string(body)
	if !strings.Contains(text, "**mystery** v0.1.0") {
		t.Fatalf("unknown capability not listed:\n%s", text)
	}
	if !strings.Contains(text, "no description") {
		t.Fatalf("unknown capability should be described generically:\n%s", text)
	}
	if strings.Contains(text, "in-memory") {
		t.Fatal("unknown capability gained an invented claim about wiring")
	}
}

func TestEditedDetectsUserChanges(t *testing.T) {
	body, err := Render(manifest("http"), template.Load())
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if Edited(body) {
		t.Fatal("freshly generated content is reported as edited")
	}
	if !Edited(append(append([]byte(nil), body...), []byte("user note\n")...)) {
		t.Fatal("an appended user note is not detected")
	}
	index := bytes.LastIndex(body, []byte(trailerPrefix))
	if index < 0 {
		t.Fatal("trailer not found")
	}
	if !Edited(body[:index]) {
		t.Fatal("a file without the trailer is not treated as edited")
	}
	if !Edited([]byte("# a user's own skill file\n")) {
		t.Fatal("an unrelated file is not treated as edited")
	}
}

func TestGenerateApplyAndRepeat(t *testing.T) {
	root := t.TempDir()
	m := manifest("http")

	first, err := Generate(root, m, template.Load())
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if first.Existing || !first.Changed {
		t.Fatalf("fresh plan = %+v", first)
	}
	if err := first.Apply(root); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	path := filepath.Join(root, filepath.FromSlash(Path))
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read generated file: %v", err)
	}

	second, err := Generate(root, m, template.Load())
	if err != nil {
		t.Fatalf("Generate repeat: %v", err)
	}
	if !second.Existing || second.Changed {
		t.Fatalf("repeat plan changed an up-to-date file: %+v", second)
	}
	if err := second.Apply(root); err != nil {
		t.Fatalf("Apply repeat: %v", err)
	}
	again, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read after repeat: %v", err)
	}
	if !bytes.Equal(written, again) {
		t.Fatal("repeat changed the generated file")
	}
}

func TestGenerateRefusesEditedFileAndPreservesOtherFiles(t *testing.T) {
	root := t.TempDir()
	other := filepath.Join(root, ".agents", "skills", "weld", "notes.md")
	if err := os.MkdirAll(filepath.Dir(other), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("my own notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	m := manifest("http")
	first, err := Generate(root, m, template.Load())
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if err := first.Apply(root); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	path := filepath.Join(root, filepath.FromSlash(Path))
	edited := append(append([]byte(nil), first.Content...), []byte("more notes\n")...)
	if err := os.WriteFile(path, edited, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Generate(root, m, template.Load()); err == nil {
		t.Fatal("expected Generate to refuse an edited file")
	}
	preserved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(preserved, edited) {
		t.Fatal("edited skill file was overwritten")
	}
	notes, err := os.ReadFile(other)
	if err != nil {
		t.Fatalf("unrelated file was removed: %v", err)
	}
	if string(notes) != "my own notes\n" {
		t.Fatal("unrelated file was modified")
	}
}

func TestGenerateRefusesEditedFileAfterCapabilityAdd(t *testing.T) {
	root := t.TempDir()
	m := manifest("http")
	first, err := Generate(root, m, template.Load())
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if err := first.Apply(root); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	path := filepath.Join(root, filepath.FromSlash(Path))
	if err := os.WriteFile(path, append([]byte(nil), first.Content...), 0o644); err != nil {
		t.Fatal(err)
	}
	// The user edits the file, then adds a capability the skill would describe.
	if err := os.WriteFile(path, []byte("user-owned\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	after := manifest("http", "db")
	if _, err := Generate(root, after, template.Load()); err == nil {
		t.Fatal("expected Generate to refuse after a capability add")
	}
}

// TestApplyRefusesConcurrentEdit proves a user edit made after Generate is a
// conflict at Apply time rather than a silent overwrite: the plan is rechecked
// against the file before it is written.
func TestApplyRefusesConcurrentEdit(t *testing.T) {
	root := t.TempDir()
	first, err := Generate(root, manifest("http"), template.Load())
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if err := first.Apply(root); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	// Plan an update against the generated file, then let the user edit the file
	// before the plan is applied.
	second, err := Generate(root, manifest("http", "db"), template.Load())
	if err != nil {
		t.Fatalf("Generate update: %v", err)
	}
	if !second.Changed {
		t.Fatal("expected the capability add to change the file")
	}
	path := filepath.Join(root, filepath.FromSlash(Path))
	edited := append(append([]byte(nil), second.Content...), []byte("user note\n")...)
	if err := os.WriteFile(path, edited, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := second.Apply(root); err == nil {
		t.Fatal("expected Apply to refuse after a concurrent edit")
	}
	preserved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(preserved, edited) {
		t.Fatal("Apply overwrote the concurrent user edit")
	}
}

// TestRenderCronMailStorageLabelsAndSeams proves the new capabilities are
// described accurately and their stable seams are listed, so a coding agent
// learns where to register cron jobs and how mail/storage are wired.
func TestRenderCronMailStorageLabelsAndSeams(t *testing.T) {
	body, err := Render(manifest("cron", "mail", "storage", "loom"), template.Load())
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	text := string(body)
	for _, want := range []string{
		"**cron** v0.1.0",
		"**mail** v0.1.0",
		"**storage** v0.1.0",
		"`internal/di/cron_jobs.go`",
		"`internal/di/cron_provider.go`",
		"`internal/di/mail_provider.go`",
		"`internal/di/storage_provider.go`",
		"schedules nothing",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("rendered skill is missing %q:\n%s", want, text)
		}
	}
}

// TestRenderCronRequiresLoom names both registration and provider seams in the
// sole supported cron composition: HTTP serve with Loom.
func TestRenderCronRequiresLoom(t *testing.T) {
	body, err := Render(manifest("config", "loom", "http", "cron"), template.Load())
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	text := string(body)
	for _, want := range []string{"`internal/di/cron_jobs.go`", "`internal/di/cron_provider.go`", "only the Loom `serve` lifecycle"} {
		if !strings.Contains(text, want) {
			t.Errorf("cron skill does not describe the supported DI composition %q:\n%s", want, text)
		}
	}
}

// TestRenderEventsNamesItsSeamsAndItsLimits proves the generated guide names the
// registration seam, the Loom provider seam and the synchronous delivery limit,
// so an agent reading it does not mistake events for a queue.
func TestRenderEventsNamesItsSeamsAndItsLimits(t *testing.T) {
	body, err := Render(manifest("loom", "events"), template.Load())
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	text := string(body)
	for _, want := range []string{
		"**events** v0.1.0",
		"`internal/di/events_listeners.go`",
		"`internal/di/events_provider.go`",
		"`events.Publisher`",
		"`events.Recorder`",
		"not a queue",
		"dispatches nothing",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("rendered skill is missing %q:\n%s", want, text)
		}
	}
}

// TestRenderMentionsUpgrade proves the generated guide tells an agent how a
// capability moves forward, so it does not hand-edit a payload file instead.
func TestRenderMentionsUpgrade(t *testing.T) {
	body, err := Render(manifest("http", "loom"), template.Load())
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	for _, want := range []string{"`weld upgrade`", "`weld upgrade --check`", "is never resurrected",
		"`weld upgrade --dry-run --json", "`upstreamDiff`", "`weld upgrade resolve <path>...`"} {
		if !strings.Contains(string(body), want) {
			t.Errorf("rendered skill is missing %q:\n%s", want, body)
		}
	}
}
