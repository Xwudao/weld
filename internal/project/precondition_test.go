package project

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestApplyRechecksDeletes(t *testing.T) {
	for _, tc := range []struct {
		name string
		want *Precondition
	}{
		{"appeared", Expect(nil, false)},
		{"edited", Expect([]byte("before"), true)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "target")
			if err := os.WriteFile(file, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			var conflict *ConflictError
			err := Apply(dir, []Operation{{Path: "target", Delete: true, Expected: tc.want}})
			if !errors.As(err, &conflict) {
				t.Fatalf("expected conflict, got %v", err)
			}
			if _, err := os.Stat(file); err != nil {
				t.Fatal(err)
			}
		})
	}
}
