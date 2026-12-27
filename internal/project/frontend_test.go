package project

import (
	"os"
	"path/filepath"
	"testing"
)

func TestManifestFrontendKind(t *testing.T) {
	t.Parallel()
	var nilManifest *Manifest
	if got := nilManifest.FrontendKind(); got != FrontendNone {
		t.Fatalf("nil manifest kind = %q, want none", got)
	}
	if nilManifest.HasFrontend() {
		t.Fatal("nil manifest reports a frontend")
	}

	m := &Manifest{}
	if m.FrontendKind() != FrontendNone || m.HasFrontend() || m.UsesInertia() {
		t.Fatalf("empty manifest = %q", m.FrontendKind())
	}

	spa := &Manifest{Capabilities: []CapabilityRef{{Name: "http"}, {Name: "web"}}}
	if spa.FrontendKind() != FrontendSPA || !spa.HasFrontend() || spa.UsesInertia() {
		t.Fatalf("web manifest = %q", spa.FrontendKind())
	}

	inertia := &Manifest{Capabilities: []CapabilityRef{{Name: "http"}, {Name: "inertia"}}}
	if inertia.FrontendKind() != FrontendInertia || !inertia.HasFrontend() || !inertia.UsesInertia() {
		t.Fatalf("inertia manifest = %q", inertia.FrontendKind())
	}
}

func TestManifestPages(t *testing.T) {
	t.Parallel()
	m := &Manifest{}
	if m.HasPage("articles") || m.PageVersion("articles") != "" {
		t.Fatal("empty manifest reports a page")
	}
	m.AddPage(PageRef{Name: "articles", Version: "0.1.0"})
	if !m.HasPage("articles") {
		t.Fatal("added page not found")
	}
	if got := m.PageVersion("articles"); got != "0.1.0" {
		t.Fatalf("PageVersion = %q, want 0.1.0", got)
	}
	if m.Pages[len(m.Pages)-1].AppliedAt == "" {
		t.Fatal("AddPage did not record AppliedAt")
	}
}

func TestManifestPagesRoundTrip(t *testing.T) {
	t.Parallel()
	m := &Manifest{
		Kind:            "weld-project",
		ManifestVersion: 2,
		Name:            "demo",
		Module:          "example.com/demo",
		Capabilities:    []CapabilityRef{{Name: "inertia", Version: "0.1.0"}},
		Pages:           []PageRef{{Name: "home", Version: "0.1.0"}},
	}
	encoded, err := m.Encode()
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ManifestName), encoded, 0o644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	loaded, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !loaded.HasPage("home") || loaded.PageVersion("home") != "0.1.0" {
		t.Fatalf("pages after round trip = %+v", loaded.Pages)
	}
	if loaded.FrontendKind() != FrontendInertia {
		t.Fatalf("frontend kind after round trip = %q", loaded.FrontendKind())
	}
}
