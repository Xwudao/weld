package template

import (
	"strings"
	"testing"
)

func TestInertiaCapabilityLoads(t *testing.T) {
	t.Parallel()
	catalog := Load()
	capability, err := catalog.Get("inertia")
	if err != nil {
		t.Fatalf("Get inertia: %v", err)
	}
	if capability.Kind != KindAdd {
		t.Errorf("kind = %q, want %q", capability.Kind, KindAdd)
	}
	if len(capability.Requires) != 1 || capability.Requires[0] != "http" {
		t.Errorf("requires = %v, want [http]", capability.Requires)
	}
	if capability.ExclusiveGroup != "frontend" {
		t.Errorf("exclusiveGroup = %q, want frontend", capability.ExclusiveGroup)
	}
	if len(capability.Pages) != 1 || capability.Pages[0].Name != "home" || capability.Pages[0].Version == "" {
		t.Fatalf("pages = %+v, want the home page", capability.Pages)
	}
	if len(capability.Files) == 0 {
		t.Fatal("inertia ships no files")
	}
	for _, file := range capability.Files {
		content, err := capability.ReadFile(file)
		if err != nil {
			t.Errorf("read %s: %v", file.Path, err)
			continue
		}
		if len(content) == 0 {
			t.Errorf("payload for %s is empty", file.Path)
		}
	}
}

func TestWebAndInertiaShareFrontendGroup(t *testing.T) {
	t.Parallel()
	catalog := Load()
	peers, err := catalog.CapabilitiesInGroup("frontend")
	if err != nil {
		t.Fatalf("CapabilitiesInGroup(frontend): %v", err)
	}
	names := make([]string, 0, len(peers))
	for _, peer := range peers {
		names = append(names, peer.Name)
	}
	if got, want := strings.Join(names, ","), "inertia,web"; got != want {
		t.Fatalf("frontend group = %q, want %q", got, want)
	}
	empty, err := catalog.CapabilitiesInGroup("nonexistent")
	if err != nil {
		t.Fatalf("CapabilitiesInGroup(nonexistent): %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("nonexistent group = %+v, want none", empty)
	}
}

func TestShippedPagesLoad(t *testing.T) {
	t.Parallel()
	pages, err := LoadPages()
	if err != nil {
		t.Fatalf("LoadPages: %v", err)
	}
	if pages.Version == "" {
		t.Fatal("pages template has no version")
	}
	if len(pages.Files) == 0 {
		t.Fatal("pages template has no files")
	}
	if len(pages.CRUD) == 0 {
		t.Fatal("pages template has no CRUD files")
	}
	for _, file := range append(append([]ModuleFile{}, pages.Files...), pages.CRUD...) {
		content, err := pages.ReadFile(file)
		if err != nil {
			t.Errorf("read %s: %v", file.Path, err)
			continue
		}
		if len(content) == 0 {
			t.Errorf("page template %s is empty", file.Path)
		}
	}
	// The inertia descriptor may only list page templates the catalog ships.
	catalog := Load()
	inertia, err := catalog.Get("inertia")
	if err != nil {
		t.Fatalf("Get inertia: %v", err)
	}
	for _, page := range inertia.Pages {
		if page.Version != pages.Version {
			t.Errorf("inertia page %s version = %q, want pages template version %q", page.Name, page.Version, pages.Version)
		}
	}
}
