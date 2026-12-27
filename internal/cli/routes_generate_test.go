package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCRUDPageAndRouteGeneration(t *testing.T) {
	dir := newCLIProject(t)
	cli := func(args ...string) (string, error) { return run(t, append(args, "--dir", dir)...) }
	if _, err := cli("routes", "generate"); err == nil {
		t.Fatal("generated without inertia")
	}
	if _, err := cli("add", "page", "article", "--crud", "--adopt"); err == nil {
		t.Fatal("accepted incompatible flags")
	}
	args := []string{"add", "page", "article", "--crud", "--with-dependencies"}
	out, err := cli(append(args, "--dry-run")...)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"web/src/routes.ts", "web/src/pages/Article/Create.tsx", "internal/pages/article/page.go"} {
		if !strings.Contains(out, path) {
			t.Errorf("dry run missing %s", path)
		}
		if _, err := os.Stat(filepath.Join(dir, path)); !os.IsNotExist(err) {
			t.Fatalf("dry run wrote %s", path)
		}
	}
	if _, err := cli(args...); err != nil {
		t.Fatal(err)
	}
	if _, err := cli(args...); err != nil {
		t.Fatal(err)
	}
	out, err = cli("routes", "--json")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"article.index", "article.create", "article.store", "article.show", "article.edit", "article.update", "article.destroy", "home.index"} {
		if !strings.Contains(out, name) {
			t.Fatalf("missing %s: %s", name, out)
		}
	}
	file := filepath.Join(dir, "web/src/routes.ts")
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cli("routes", "generate", "--check"); err != nil {
		t.Fatal(err)
	}
	page := filepath.Join(dir, "internal/pages/article/page.go")
	source, err := os.ReadFile(page)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(page, []byte(strings.Replace(string(source), `Group("/article")`, `Group("/news")`, 1)), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := cli("routes", "generate", "--check"); err == nil {
		t.Fatal("did not detect stale routes")
	}
	if _, err := cli("routes", "generate", "--dry-run"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(file); string(b) != string(before) {
		t.Fatal("check or dry run changed file")
	}
	if _, err := cli("routes", "generate"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(file); !strings.Contains(string(b), `"/news"`) {
		t.Fatal("new prefix not reflected")
	}
	if err := os.WriteFile(file, []byte("local file"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := cli("add", "page", "another"); err == nil {
		t.Fatal("overwrote user route file")
	}
	if _, err := os.Stat(filepath.Join(dir, "internal/pages/another")); !os.IsNotExist(err) {
		t.Fatal("partial page after conflict")
	}
}
