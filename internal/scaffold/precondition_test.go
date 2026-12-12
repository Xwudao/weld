package scaffold

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Xwudao/weld/internal/project"
)

func TestAddRejectsStalePlan(t *testing.T) {
	for _, name := range []string{project.ManifestName, "go.mod", "Makefile"} {
		t.Run(name, func(t *testing.T) {
			dir := create(t, t.TempDir())
			plan, err := Add(Request{Dir: dir, Catalog: newCatalog(), WithDependencies: true}, "http", "db")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, name), []byte("saved after planning"), 0o644); err != nil {
				t.Fatal(err)
			}
			before := snapshotTree(t, dir)
			var conflict *project.ConflictError
			if err := plan.Apply(); !errors.As(err, &conflict) || conflict.Path != name {
				t.Fatalf("expected conflict on %s, got %v", name, err)
			}
			if !reflect.DeepEqual(before, snapshotTree(t, dir)) {
				t.Fatal("stale plan changed the project")
			}
		})
	}
}
