package httpcontract

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Xwudao/weld/internal/project"
)

// TestListRoutesKeepsInertiaPageCapabilityOutOfTheJSONContract proves page
// routes are read as page routes, never as JSON API operations of the inertia
// or web capability, while ordinary module routes still are.
func TestListRoutesKeepsInertiaPagesOutOfTheJSONContract(t *testing.T) {
	t.Parallel()
	dir := routeFixture(t, "http", "inertia")
	m, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.AddPage(project.PageRef{Name: "home", Version: "0.1.0"})
	m.AddPage(project.PageRef{Name: "articles", Version: "0.1.0"})
	encoded, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, dir, "weld.json", string(encoded))

	table, err := ListRoutes(context.Background(), dir)
	if err != nil {
		t.Fatalf("ListRoutes: %v", err)
	}
	// The module's own JSON routes are still listed.
	foundWidget := false
	for _, route := range table.Routes {
		if route.Module == "inertia" || route.Module == "web" {
			t.Errorf("route %+v came from a page capability", route)
		}
		if strings.Contains(route.Path, "/pages/") {
			t.Errorf("route %+v looks like a page route", route)
		}
		if route.Module == "widget" && strings.HasPrefix(route.Path, "/api/") {
			foundWidget = true
		}
	}
	if !foundWidget {
		t.Fatalf("module routes missing from %+v", table.Routes)
	}
	unread := strings.Join(table.Unread, "\n")
	for _, want := range []string{
		"internal/pages/home",
		"internal/pages/articles",
	} {
		if !strings.Contains(unread, want) {
			t.Errorf("Unread is missing %q:\n%s", want, unread)
		}
	}
	encodedTable, err := json.Marshal(table)
	if err != nil {
		t.Fatalf("route table is not JSON serializable: %v", err)
	}
	if !strings.Contains(string(encodedTable), `"unread"`) {
		t.Fatalf("JSON table lost unread entries: %s", encodedTable)
	}
}

// TestListRoutesWithoutModulesStillReportsInertiaPages covers an Inertia
// project that has no business module yet: the table has no routes and still
// discloses that pages exist and are not exported.
func TestListRoutesWithoutModulesStillReportsInertiaPages(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFixture(t, dir, "go.mod", "module example.com/source\n\ngo 1.23\n")
	m := project.NewManifest("source", "example.com/source", "test")
	m.AddCapability(project.CapabilityRef{Name: "http", Version: "test"})
	m.AddCapability(project.CapabilityRef{Name: "inertia", Version: "test"})
	m.AddPage(project.PageRef{Name: "home", Version: "0.1.0"})
	encoded, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, dir, "weld.json", string(encoded))

	table, err := ListRoutes(context.Background(), dir)
	if err != nil {
		t.Fatalf("ListRoutes: %v", err)
	}
	if len(table.Routes) != 0 {
		t.Fatalf("routes = %+v, want none", table.Routes)
	}
	unread := strings.Join(table.Unread, "\n")
	if !strings.Contains(unread, "internal/pages/home") || !strings.Contains(unread, "inertia:") {
		t.Fatalf("unread = %q", unread)
	}
}
