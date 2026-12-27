package doctor

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Xwudao/weld/internal/project"
)

type finding struct {
	name  string
	level Level
	msg   string
}

func runInertiaCheck(t *testing.T, dir string, manifest *project.Manifest, env string, bunAvailable bool) []finding {
	t.Helper()
	var findings []finding
	add := func(name string, level Level, format string, args ...any) {
		findings = append(findings, finding{name: name, level: level, msg: fmt.Sprintf(format, args...)})
	}
	lookPath := func(string) (string, error) {
		if bunAvailable {
			return "/usr/local/bin/bun", nil
		}
		return "", errors.New("not found")
	}
	lookupEnv := func(string) (string, bool) {
		if env == "" {
			return "", false
		}
		return env, true
	}
	checkInertia(dir, manifest, lookPath, lookupEnv, add)
	return findings
}

func inertiaManifest() *project.Manifest {
	m := &project.Manifest{}
	m.AddCapability(project.CapabilityRef{Name: "http", Version: "0.11.0"})
	m.AddCapability(project.CapabilityRef{Name: "inertia", Version: "0.1.0"})
	return m
}

func writeInertiaFiles(t *testing.T, dir string) {
	t.Helper()
	for _, rel := range append(append([]string{}, inertiaFiles...),
		"internal/pages/home/page.go",
		"internal/web/dist/.vite/manifest.json",
		"web/dist-ssr/app.js",
		"internal/inertiassr/dist/app.js",
	) {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func levelOf(findings []finding, name string) Level {
	for _, item := range findings {
		if item.name == name {
			return item.level
		}
	}
	return ""
}

func TestCheckInertiaReportsMissingFilesAndBuild(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	manifest := inertiaManifest()
	findings := runInertiaCheck(t, dir, manifest, "", false)
	if got := levelOf(findings, "inertia"); got != LevelFail {
		t.Fatalf("inertia level = %q, want fail: %+v", got, findings)
	}
	if got := levelOf(findings, "inertia build"); got != LevelWarn {
		t.Fatalf("inertia build level = %q, want warn", got)
	}
	if got := levelOf(findings, "inertia ssr bundle"); got != LevelOK {
		t.Fatalf("inertia ssr bundle level = %q, want ok when SSR is off", got)
	}
}

func TestCheckInertiaHealthyProject(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	manifest := inertiaManifest()
	manifest.AddPage(project.PageRef{Name: "home", Version: "0.1.0"})
	writeInertiaFiles(t, dir)

	findings := runInertiaCheck(t, dir, manifest, "", false)
	for _, name := range []string{"inertia", "pages", "inertia build", "inertia ssr bundle"} {
		if got := levelOf(findings, name); got != LevelOK {
			t.Errorf("%s level = %q, want ok: %+v", name, got, findings)
		}
	}
	if len(findings) != 4 {
		t.Fatalf("findings = %+v, want four ok checks and no SSR endpoint check", findings)
	}
}

func TestCheckInertiaWarnsOnMissingPageAndUnregisteredPage(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	manifest := inertiaManifest()
	manifest.AddPage(project.PageRef{Name: "gone", Version: "0.1.0"})
	writeInertiaFiles(t, dir)
	if err := os.MkdirAll(filepath.Join(dir, "internal", "pages", "draft"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "internal", "pages", "draft", "page.go"), []byte("package draft\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	findings := runInertiaCheck(t, dir, manifest, "", false)
	var pagesFindings []finding
	for _, item := range findings {
		if item.name == "pages" {
			pagesFindings = append(pagesFindings, item)
		}
	}
	failed, warned := false, false
	for _, item := range pagesFindings {
		if item.level == LevelFail && strings.Contains(item.msg, "gone") {
			failed = true
		}
		if item.level == LevelWarn && strings.Contains(item.msg, "draft") && strings.Contains(item.msg, "--adopt") {
			warned = true
		}
	}
	if !failed || !warned {
		t.Fatalf("pages findings = %+v", pagesFindings)
	}
}

func TestInertiaDoctorUsesConfigAndRedactsEndpoint(t *testing.T) {
	dir := t.TempDir()
	writeInertiaFiles(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "config.yml"), []byte("inertia:\n  ssr:\n    enabled: true\n    port: 13901\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if got := levelOf(runInertiaCheck(t, dir, inertiaManifest(), "", false), "inertia ssr endpoint"); got != LevelWarn {
		t.Fatal("missing Bun not diagnosed")
	}
	findings := runInertiaCheck(t, dir, inertiaManifest(), "http://ssr:13902/render?key=sentinel", false)
	if levelOf(findings, "inertia ssr endpoint") != LevelOK || strings.Contains(fmt.Sprint(findings), "sentinel") {
		t.Fatal("endpoint override or redaction failed")
	}
}

func TestDoctorManagedRuntimeOverrides(t *testing.T) {
	env := map[string]string{"INERTIA_SSR_ENABLED": "true", "INERTIA_SSR_BUN": "custom-bun"}
	enabled, local, bun, err := inertiaSSRMode(t.TempDir(), func(key string) (string, bool) { v, ok := env[key]; return v, ok })
	if err != nil || !enabled || !local || bun != "custom-bun" {
		t.Fatal("managed runtime override not respected")
	}
}

func TestCheckInertiaSSREndpoint(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	manifest := inertiaManifest()
	writeInertiaFiles(t, dir)

	// Local endpoint with bun available: ok.
	findings := runInertiaCheck(t, dir, manifest, "http://127.0.0.1:13714/render", true)
	if got := levelOf(findings, "inertia ssr endpoint"); got != LevelOK {
		t.Fatalf("local endpoint with bun = %q, want ok: %+v", got, findings)
	}
	// Local endpoint without bun: warn.
	findings = runInertiaCheck(t, dir, manifest, "http://127.0.0.1:13714/render", false)
	if got := levelOf(findings, "inertia ssr endpoint"); got != LevelWarn {
		t.Fatalf("local endpoint without bun = %q, want warn: %+v", got, findings)
	}
	// Remote endpoint needs no local bun: ok.
	findings = runInertiaCheck(t, dir, manifest, "http://ssr.internal:13714/render", false)
	if got := levelOf(findings, "inertia ssr endpoint"); got != LevelOK {
		t.Fatalf("remote endpoint = %q, want ok: %+v", got, findings)
	}
	// Missing bundle while SSR is configured: warn.
	if err := os.Remove(filepath.Join(dir, "web", "dist-ssr", "app.js")); err != nil {
		t.Fatal(err)
	}
	findings = runInertiaCheck(t, dir, manifest, "http://ssr.internal:13714/render", false)
	if got := levelOf(findings, "inertia ssr bundle"); got != LevelWarn {
		t.Fatalf("missing bundle with SSR configured = %q, want warn: %+v", got, findings)
	}
}

func TestIsLoopbackURL(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"http://127.0.0.1:13714/render", "http://localhost:13714/render", "http://[::1]:13714/render", "https://LOCALHOST/render"} {
		if !isLoopbackURL(raw) {
			t.Errorf("isLoopbackURL(%q) = false, want true", raw)
		}
	}
	for _, raw := range []string{"http://10.0.0.2:13714/render", "http://ssr:13714/render", "http://127.0.0.1.example.com/render", ""} {
		if isLoopbackURL(raw) {
			t.Errorf("isLoopbackURL(%q) = true, want false", raw)
		}
	}
}
