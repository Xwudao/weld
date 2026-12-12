package cli

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/Xwudao/weld/internal/project"
)

func TestProjectWriterLock(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "new", "demo", "--dir", root); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "demo")
	unlock, err := project.Lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "http"}, {"add", "module", "users"}, {"remove", "module", "users"}, {"upgrade"}, {"upgrade", "resolve", "--all"}, {"gen", "loom"}} {
		var conflict *project.ConflictError
		if _, err := run(t, append(args, "--dir", dir)...); !errors.As(err, &conflict) {
			t.Errorf("%v: want lock conflict, got %v", args, err)
		}
	}
	for _, args := range [][]string{{"add", "config", "--with-dependencies", "--dry-run"}, {"list"}, {"upgrade", "--check"}} {
		if _, err := run(t, append(args, "--dir", dir)...); err != nil {
			t.Errorf("%v: %v", args, err)
		}
	}
	if err := unlock(); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "add", "unknown", "--dir", dir); err == nil {
		t.Fatal("expected planning failure")
	}
	if _, err := run(t, "upgrade", "--dir", dir); err != nil {
		t.Fatalf("lock leaked on error: %v", err)
	}
}
