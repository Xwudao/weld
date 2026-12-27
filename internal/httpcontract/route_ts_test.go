package httpcontract

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Xwudao/weld/internal/project"
)

func TestPlanNamedPageRoutes(t *testing.T) {
	dir := t.TempDir()
	m := project.NewManifest("site", "example.com/site", "test")
	m.AddCapability(project.CapabilityRef{Name: "http", Version: "test"})
	m.AddCapability(project.CapabilityRef{Name: "inertia", Version: "test"})
	m.AddPage(project.PageRef{Name: "blog", Version: "test"})
	src := `package blog
import hx "example.com/site/internal/httpx"
const prefix="/blog"
func(p *Page) Register(r *hx.Router){
 group:=r.Group(prefix).Require("member")
 group.Get("/{id}",p.Show,hx.Name("blog.show"))
 group.Get("/{id}/files/{path...}",p.Files,hx.Name("blog.files.show"),hx.Open(),hx.Policy("files"))
 r.Get("/{$}",p.Home,hx.Name("home.index"))
}`
	const path = "internal/pages/blog/page.go"
	plan := func(source string) (*project.Operation, error) {
		return PlanRoutes(dir, m, map[string][]byte{path: []byte(source)})
	}
	op, err := plan(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"home.index": () => "/"`, `"blog.show": (p_id: string | number)`, `rest(p_path)`, `files: { show:`} {
		if !strings.Contains(string(op.Content), want) {
			t.Errorf("missing %s", want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, routeFile)); !os.IsNotExist(err) {
		t.Fatal("planning wrote routes")
	}
	if err := project.Apply(dir, []project.Operation{*op}); err != nil {
		t.Fatal(err)
	}
	if op, err := plan(src); err != nil || op != nil {
		t.Fatal("regeneration was not stable")
	}
	for _, bad := range []string{strings.Replace(src, "blog.files.show", "blog.show", 1), strings.Replace(src, "blog.files.show", "blog.show.files", 1), strings.Replace(src, "blog.show", "blog.bad-name", 1), strings.Replace(src, `"/{id}"`, `dynamic()`, 1)} {
		if _, err := plan(bad); err == nil {
			t.Fatal("accepted unsafe, dynamic or ambiguous registration")
		}
	}
	raw, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, dir, "weld.json", string(raw))
	writeFixture(t, dir, path, src)
	table, err := ListRoutes(context.Background(), dir)
	if err != nil || len(table.Routes) != 3 || len(table.Unread) != 0 {
		t.Fatalf("%+v %v", table, err)
	}
	for _, route := range table.Routes {
		if route.Name == "blog.files.show" && (route.Path != "/blog/{id}/files/{path...}" || strings.Join(route.Policies, ",") != "files") {
			t.Fatal(route)
		}
	}
	changed := strings.Replace(src, "/blog\"", "/news\"", 1)
	next, err := plan(changed)
	if err != nil || next == nil {
		t.Fatal("changed URL missing from plan")
	}
	writeFixture(t, dir, routeFile, string(op.Content)+"// project edit\n")
	if err := project.Apply(dir, []project.Operation{*next}); err == nil {
		t.Fatal("racing edit overwritten")
	}
	if _, err := plan(changed); err == nil || !strings.Contains(err.Error(), "local edits") {
		t.Fatalf("expected edit conflict, got %v", err)
	}
}

func TestPlanRoutesSkipsProjectsWithoutNamedRoutes(t *testing.T) {
	dir := t.TempDir()
	m := project.NewManifest("site", "example.com/site", "test")
	m.AddCapability(project.CapabilityRef{Name: "http", Version: "test"})
	m.AddCapability(project.CapabilityRef{Name: "inertia", Version: "test"})
	m.AddPage(project.PageRef{Name: "home", Version: "test"})
	op, err := PlanRoutes(dir, m, nil)
	if err != nil || op != nil {
		t.Fatalf("unnamed page generated %v %v", op, err)
	}
	if _, err := os.Stat(filepath.Join(dir, routeFile)); !os.IsNotExist(err) {
		t.Fatal("wrote helper file")
	}
}

func TestRoutePathRejectsInvalidPatterns(t *testing.T) {
	for _, pattern := range []string{"//foreign", "/x/{id}/{id}", "/x/{path...}/end", "/x/../y", "/x/{bad-name}", "/x?query", "/x/{\u0024}/y"} {
		if _, _, err := pathFunction(pattern); err == nil {
			t.Errorf("accepted %s", pattern)
		}
	}
}
