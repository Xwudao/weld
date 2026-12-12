// Package http holds the descriptor contract test for the http capability. The
// payloads under files/ are Go templates for a generated project, so their tests
// are the templates themselves; this test guards the placement rule that keeps
// the HTTP layer readable: a generic middleware belongs to the toolkit, a
// configurable one to internal/middleware, and internal/httpserver only orders
// the chain.
package http

import (
	"encoding/json"
	"io/fs"
	"path"
	"strings"
	"testing"

	"github.com/Xwudao/weld/internal/semver"
	weldtemplate "github.com/Xwudao/weld/internal/weldtemplate"
)

type descriptor struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Kind    string `json:"kind"`
	Summary string `json:"summary"`
	Files   []struct {
		Path   string `json:"path"`
		Source string `json:"source"`
		Role   string `json:"role"`
	} `json:"files"`
	Changes []struct {
		Version string   `json:"version"`
		Summary string   `json:"summary"`
		Actions []string `json:"actions"`
	} `json:"changes"`
}

func readDescriptor(t *testing.T) descriptor {
	t.Helper()
	raw, err := fs.ReadFile(weldtemplate.FS(), "capabilities/http/capability.json")
	if err != nil {
		t.Fatalf("read descriptor: %v", err)
	}
	var d descriptor
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatalf("invalid descriptor: %v", err)
	}
	return d
}

func readPayload(t *testing.T, source string) string {
	t.Helper()
	raw, err := fs.ReadFile(weldtemplate.FS(), path.Join("capabilities/http", source))
	if err != nil {
		t.Fatalf("read %s: %v", source, err)
	}
	return string(raw)
}

// TestHTTPToolkitKeepsTheToolkitConfigFree proves internal/httpx reads no
// project type: a middleware that needs configuration or a service is built in
// internal/middleware instead, which is what lets weld upgrade the toolkit
// without touching project code.
func TestHTTPToolkitKeepsTheToolkitConfigFree(t *testing.T) {
	d := readDescriptor(t)
	if d.Kind != "add" || d.Version == "" || d.Summary == "" {
		t.Fatalf("descriptor is incomplete: %+v", d)
	}
	for _, file := range d.Files {
		if !strings.HasPrefix(file.Path, "internal/httpx/") || file.Role != "" {
			continue
		}
		body := readPayload(t, file.Source)
		for _, forbidden := range []string{
			"__module__/internal/config",
			"__module__/internal/middleware",
			"__module__/internal/httpserver",
		} {
			if strings.Contains(body, forbidden) {
				t.Errorf("%s imports %s; the toolkit must stay a leaf package weld can upgrade", file.Path, forbidden)
			}
		}
	}
}

// TestHTTPChainSeamOrdersAndNothingElse proves the project-owned chain file
// carries no middleware implementation and no configuration translation, so the
// rule "new middleware goes to internal/middleware" cannot be missed by reading
// the file the project actually edits.
func TestHTTPChainSeamOrdersAndNothingElse(t *testing.T) {
	d := readDescriptor(t)
	var source string
	for _, file := range d.Files {
		if file.Path == "internal/httpserver/middleware.go" {
			source = file.Source
			if file.Role != "seam" {
				t.Fatalf("the chain is role %q, want seam: the project owns its order", file.Role)
			}
		}
	}
	if source == "" {
		t.Fatal("http does not ship internal/httpserver/middleware.go")
	}
	body := readPayload(t, source)
	for _, want := range []string{"func middlewareChain(", "middleware.CORS(cfg)", "httpx.ClientIP(", "outer-to-inner", "internal/middleware"} {
		if !strings.Contains(body, want) {
			t.Errorf("the chain seam is missing %q", want)
		}
	}
	for _, forbidden := range []string{"cfg.CORS.Enabled", "cfg.ValidateRateLimit", "http.HandlerFunc"} {
		if strings.Contains(body, forbidden) {
			t.Errorf("the chain seam contains %q; an implementation belongs to internal/middleware", forbidden)
		}
	}
}

// TestHTTPMiddlewareFilesAreDocumented proves the placement rule is written where
// a developer looks first: the package has documentation, and every shipped file
// in it appears in the README table.
func TestHTTPMiddlewareFilesAreDocumented(t *testing.T) {
	d := readDescriptor(t)
	readme := readPayload(t, "files/README.md")
	var shipped []string
	for _, file := range d.Files {
		if !strings.HasPrefix(file.Path, "internal/middleware/") {
			continue
		}
		shipped = append(shipped, file.Path)
		if file.Role != "" {
			t.Errorf("%s is role %q; a capability middleware is a payload, not a seam", file.Path, file.Role)
		}
		if !strings.HasSuffix(file.Path, "_test.go") && !strings.Contains(readme, path.Base(file.Path)) {
			t.Errorf("%s is shipped but missing from the HTTP README table", file.Path)
		}
	}
	for _, want := range []string{"internal/middleware/doc.go", "internal/middleware/cors.go"} {
		found := false
		for _, file := range shipped {
			found = found || file == want
		}
		if !found {
			t.Errorf("http does not ship %s", want)
		}
	}
	if !strings.Contains(readPayload(t, "files/middleware_doc.go.tmpl"), "internal/httpserver/middleware.go") {
		t.Error("the middleware package documentation does not point at the chain file")
	}
}

// TestHTTPVersionShipsTheMiddlewareSplit guards the upgrade contract: the
// placement change is a payload change, so it needs a version, a changelog entry
// and an action for every step an existing project takes by hand.
func TestHTTPVersionShipsTheMiddlewareSplit(t *testing.T) {
	d := readDescriptor(t)
	const splitVersion = "0.10.0"
	if order, err := semver.Compare(d.Version, splitVersion); err != nil || order < 0 {
		t.Fatalf("http version = %q, want at least %s", d.Version, splitVersion)
	}
	var found bool
	for _, change := range d.Changes {
		if change.Version != splitVersion {
			continue
		}
		found = true
		if len(change.Actions) == 0 {
			t.Error("the middleware split ships no action for an existing project")
		}
	}
	if !found {
		t.Fatalf("no changelog entry for %s", splitVersion)
	}
}
