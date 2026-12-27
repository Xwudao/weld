package docker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Xwudao/weld/internal/project"
	"github.com/Xwudao/weld/internal/projectcfg"
)

func TestFilesWithFrontendInertia(t *testing.T) {
	t.Parallel()
	dir := projectDir(t)
	files, err := FilesWithFrontend(dir, nil, project.FrontendInertia, true)
	if err != nil {
		t.Fatal(err)
	}
	df := files["Dockerfile"]
	if !strings.Contains(df, metaMarker+" web=true http=true frontend=inertia") {
		t.Fatalf("metadata line is wrong:\n%s", df)
	}
	for _, want := range []string{
		"FROM --platform=$BUILDPLATFORM node:22-bookworm-slim AS web",
		"FROM oven/bun:1-alpine AS ssr\nWORKDIR /app\nENV INERTIA_SSR_HOST=0.0.0.0",
		"pnpm run build:client && pnpm run build:ssr",
		"COPY --from=web /src/internal/web/dist ./internal/web/dist",
		"FROM oven/bun:1-alpine AS ssr",
		"COPY --from=web /src/web/dist-ssr/app.js ./ssr/app.js",
		"EXPOSE 13714",
		`ENTRYPOINT ["bun", "ssr/app.js"]`,
		"FROM oven/bun:1-slim\nUSER bun",
		"COPY --from=web /src/internal/inertiassr/dist/app.js ./internal/inertiassr/dist/app.js",
		`ENTRYPOINT ["/app/app"]`,
	} {
		if !strings.Contains(df, want) {
			t.Errorf("Inertia Dockerfile is missing %q:\n%s", want, df)
		}
	}
	if meta := parseMetadata([]byte(df)); !meta.present || !meta.web || !meta.http || meta.frontend != "inertia" {
		t.Fatalf("parsed metadata = %+v", meta)
	}
}

func TestFilesWithFrontendSPAAndNoneHaveNoSSRStage(t *testing.T) {
	t.Parallel()
	dir := projectDir(t)
	spa, err := FilesWithFrontend(dir, nil, project.FrontendSPA, true)
	if err != nil {
		t.Fatal(err)
	}
	if meta := parseMetadata([]byte(spa["Dockerfile"])); meta.frontend != "spa" {
		t.Fatalf("SPA metadata = %+v", meta)
	}
	for _, unwanted := range []string{"AS ssr", "oven/bun", "INERTIA_SSR_HOST", "build:client"} {
		if strings.Contains(spa["Dockerfile"], unwanted) {
			t.Errorf("SPA Dockerfile contains Inertia-only %q", unwanted)
		}
	}
	none, err := FilesWithFrontend(dir, nil, project.FrontendNone, false)
	if err != nil {
		t.Fatal(err)
	}
	if meta := parseMetadata([]byte(none["Dockerfile"])); meta.frontend != "none" || meta.web {
		t.Fatalf("none metadata = %+v", meta)
	}
	if strings.Contains(none["Dockerfile"], " AS web") {
		t.Error("a project without a frontend has a web stage")
	}
}

func TestFilesWithFrontendInertiaRespectsWebDisabled(t *testing.T) {
	t.Parallel()
	dir := projectDir(t)
	cfg := &projectcfg.Config{Build: projectcfg.BuildConfig{Web: boolPtr(false)}}
	files, err := FilesWithFrontend(dir, cfg, project.FrontendInertia, true)
	if err != nil {
		t.Fatal(err)
	}
	df := files["Dockerfile"]
	if strings.Contains(df, " AS web") || strings.Contains(df, "AS ssr") {
		t.Fatalf("web disabled but frontend stages remain:\n%s", df)
	}
	if !strings.Contains(df, "web=false http=true frontend=inertia") {
		t.Fatalf("metadata = %s", df)
	}
}

func TestRunWarnsWhenDockerfileIsStaleForInertia(t *testing.T) {
	t.Parallel()
	dir := projectDir(t)
	files, err := FilesWithFrontend(dir, nil, project.FrontendSPA, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte(files["Dockerfile"]), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errBuf strings.Builder
	if _, err := Run(Request{Dir: dir, Name: "demo", WebInstalled: true, Inertia: true, HTTPInstalled: true, DryRun: true, Stdout: &out, Stderr: &errBuf}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(errBuf.String(), "frontend=spa") || !strings.Contains(errBuf.String(), "frontend=inertia") {
		t.Fatalf("stale warning = %q", errBuf.String())
	}

	// A Dockerfile generated for inertia is not stale.
	files, err = FilesWithFrontend(dir, nil, project.FrontendInertia, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte(files["Dockerfile"]), 0o644); err != nil {
		t.Fatal(err)
	}
	errBuf.Reset()
	if _, err := Run(Request{Dir: dir, Name: "demo", WebInstalled: true, Inertia: true, HTTPInstalled: true, DryRun: true, Stdout: &out, Stderr: &errBuf}); err != nil {
		t.Fatal(err)
	}
	if errBuf.Len() != 0 {
		t.Fatalf("unexpected stale warning: %q", errBuf.String())
	}
}

func boolPtr(v bool) *bool { return &v }
