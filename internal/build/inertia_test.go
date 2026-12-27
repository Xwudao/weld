package build

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Xwudao/weld/internal/projectcfg"
)

func TestBuildInertiaRunsClientAndSSRStepsAndEmbedsBundle(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	webDir := filepath.Join(dir, "web")
	if err := os.MkdirAll(webDir, 0o755); err != nil {
		t.Fatal(err)
	}
	var calls []call
	runner := func(name, cwd string, env []string, args ...string) error {
		calls = append(calls, call{name: name, dir: cwd, env: env, args: args})
		if name == "pnpm" && len(args) == 2 && args[1] == "check:ssr-bundle" {
			ssrDir := filepath.Join(dir, "internal", "inertiassr", "dist")
			if err := os.MkdirAll(ssrDir, 0o755); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(ssrDir, "app.js"), []byte("bundle"), 0o644)
		}
		return nil
	}
	result, err := Run(Request{Dir: dir, Name: "demo", WebInstalled: true, Inertia: true, Runner: runner})
	if err != nil {
		t.Fatal(err)
	}
	if !result.WebBuilt {
		t.Fatal("WebBuilt = false")
	}
	if got, want := result.SSRBundle, "internal/inertiassr/dist/app.js"; got != want {
		t.Fatalf("SSRBundle = %q, want %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(dir, "bin", "ssr")); !os.IsNotExist(err) {
		t.Fatal("unexpected companion output")
	}
	if len(calls) != 6 {
		t.Fatalf("calls = %d, want install, typecheck, build:client, build:ssr, check:ssr-bundle, go build", len(calls))
	}
	for i, want := range []string{"install", "run typecheck", "run build:client", "run build:ssr", "run check:ssr-bundle"} {
		if calls[i].name != "pnpm" || calls[i].dir != webDir {
			t.Errorf("call %d = %+v, want pnpm in web/", i, calls[i])
		}
		if got := strings.Join(calls[i].args, " "); got != want {
			t.Errorf("call %d args = %q, want %q", i, got, want)
		}
	}
	if calls[5].name != "go" {
		t.Errorf("last call = %+v, want go build", calls[5])
	}
}

func TestBuildInertiaPreservesLastBundleOnFailure(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(dir, "internal", "inertiassr", "dist", "app.js")
	if err := os.MkdirAll(filepath.Dir(stale), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stale, []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	runner := func(name, _ string, _ []string, args ...string) error {
		if name == "pnpm" && len(args) == 2 && args[1] == "build:client" {
			return errors.New("client build failed")
		}
		return nil
	}
	if _, err := Run(Request{Dir: dir, Name: "demo", WebInstalled: true, Inertia: true, Runner: runner}); err == nil {
		t.Fatal("build succeeded, want the client build error")
	}
	if got, err := os.ReadFile(stale); err != nil || string(got) != "stale" {
		t.Fatal("failed build modified the last successful bundle")
	}
}

func TestBuildInertiaWithoutWebStepEmbedsPreparedBundle(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "internal", "inertiassr", "dist"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "internal", "inertiassr", "dist", "app.js"), []byte("prepared"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := &projectcfg.Config{Build: projectcfg.BuildConfig{Web: boolPtr(false)}}
	var calls []call
	result, err := Run(Request{Dir: dir, Name: "demo", Config: cfg, WebInstalled: true, Inertia: true, Runner: recorder(&calls)})
	if err != nil {
		t.Fatal(err)
	}
	if result.WebBuilt {
		t.Fatal("WebBuilt = true with build.web: false")
	}
	if result.SSRBundle != "internal/inertiassr/dist/app.js" {
		t.Fatalf("SSRBundle = %q", result.SSRBundle)
	}
	if len(calls) != 1 || calls[0].name != "go" {
		t.Fatalf("calls = %+v, want only go build", calls)
	}
}

func TestBuildInertiaWithoutWebStepAndNoBundleSkipsSSR(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cfg := &projectcfg.Config{Build: projectcfg.BuildConfig{Web: boolPtr(false)}}
	var calls []call
	result, err := Run(Request{Dir: dir, Name: "demo", Config: cfg, WebInstalled: true, Inertia: true, Runner: recorder(&calls)})
	if err != nil {
		t.Fatal(err)
	}
	if result.SSRBundle != "" {
		t.Fatalf("SSRBundle = %q, want empty", result.SSRBundle)
	}
}

func TestBuildInertiaRequiresVerifiedEmbedInput(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "web"), 0755); err != nil {
		t.Fatal(err)
	}
	var calls []call
	_, err := Run(Request{Dir: dir, Name: "demo", WebInstalled: true, Inertia: true, Runner: recorder(&calls)})
	if err == nil || !strings.Contains(err.Error(), "internal/inertiassr/dist/app.js") {
		t.Fatalf("missing bundle: %v", err)
	}
	for _, call := range calls {
		if call.name == "go" {
			t.Fatal("built without verified bundle")
		}
	}
}

func TestBuildSPADoesNotProduceSSRBundle(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	var calls []call
	result, err := Run(Request{Dir: dir, Name: "demo", WebInstalled: true, Runner: recorder(&calls)})
	if err != nil {
		t.Fatal(err)
	}
	if result.SSRBundle != "" {
		t.Fatalf("SPA build reported SSR bundle %q", result.SSRBundle)
	}
	if len(calls) != 3 || !strings.Contains(strings.Join(calls[1].args, " "), "run build") {
		t.Fatalf("SPA calls = %+v", calls)
	}
}
