package project

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTransactionOnlyRestoresWrittenFiles(t *testing.T) {
	dir := t.TempDir()
	first, last := filepath.Join(dir, "first"), filepath.Join(dir, "last")
	if err := os.WriteFile(first, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	tx, err := Begin(dir, []Operation{{Path: "first", Delete: true}, {Path: "new"}, {Path: "last"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(last, []byte("external"), 0o644); err != nil {
		t.Fatal(err)
	}
	var conflict *ConflictError
	if err := tx.Finish(tx.Write()); !errors.As(err, &conflict) || conflict.Path != "last" {
		t.Fatalf("expected a late conflict, got %v", err)
	}
	for path, want := range map[string]string{first: "original", last: "external"} {
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Errorf("%s: %q, %v", path, got, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "new")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("new file survived: %v", err)
	}
}

func TestTransactionReportsRecoveryFailure(t *testing.T) {
	dir := t.TempDir()
	tx, err := Begin(dir, []Operation{{Path: "blocked"}, {Path: "other"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Write(); err != nil {
		t.Fatal(err)
	}
	blocked := filepath.Join(dir, "blocked")
	if err := os.Remove(blocked); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(blocked, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(blocked, "keep"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	cause := errors.New("generator failed")
	if err := tx.Finish(cause); !errors.Is(err, cause) || !strings.Contains(err.Error(), "rollback also failed") {
		t.Fatalf("lost failure: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "other")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rollback stopped early: %v", err)
	}
}
