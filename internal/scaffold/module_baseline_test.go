package scaffold

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Xwudao/weld/internal/project"
)

func TestApplyRestoresBeforeCheckChanges(t *testing.T) {
	for _, stage := range []string{"preflight", "write", "refresh"} {
		t.Run(stage, func(t *testing.T) {
			dir := create(t, t.TempDir())
			mod := filepath.Join(dir, goModPath)
			before := readFile(t, mod)
			target := filepath.Join(dir, "note")
			r := &Result{
				Dir:        dir,
				Operations: []project.Operation{{Path: "note", Content: []byte("planned")}},
				Verify:     []string{"mod", "edit", "-require=example.com/dep@v1.0.0"},
			}
			r.preflight = func() error {
				if before == readFile(t, mod) {
					t.Fatal("before-check did not edit go.mod")
				}
				if stage == "refresh" {
					return nil
				}
				if err := os.WriteFile(target, []byte("external"), 0o644); err != nil {
					t.Fatal(err)
				}
				if stage == "preflight" {
					return errors.New("rejected")
				}
				return nil
			}
			if stage == "refresh" {
				r.Operations = append(r.Operations, project.Operation{Path: project.ManifestName, Overwrite: true, Content: []byte("invalid")})
			}
			if err := r.Apply(); err == nil {
				t.Fatal("expected failure")
			}
			if before != readFile(t, mod) {
				t.Fatal("before-check edit survived rollback")
			}
			mustLoad(t, dir)
			if stage != "refresh" && readFile(t, target) != "external" {
				t.Fatal("rollback clobbered an unrelated edit")
			}
		})
	}
}

// TestApplyRefreshesModuleFilesItsCheckRewrote proves the baseline of a
// toolchain-owned module file follows a rewrite this run caused, whichever step
// caused it: the pre-write check runs with -mod=mod too, so a dependency it
// resolves would otherwise stay recorded at the old content and be reported as
// drift the project never introduced.
func TestApplyRefreshesModuleFilesItsCheckRewrote(t *testing.T) {
	t.Parallel()
	dir := create(t, t.TempDir())

	recorded := func() string {
		t.Helper()
		entry, ok := mustLoad(t, dir).FileEntry(goModPath)
		if !ok {
			t.Fatalf("%s is not recorded in the manifest", goModPath)
		}
		return entry.SHA256
	}
	before := recorded()

	result := &Result{
		Dir:        dir,
		Operations: []project.Operation{{Path: "notes.txt", Content: []byte("written\n")}},
		// The pre-write check runs this too, so it proves a rewrite before the
		// files are written is still attributed to this run. It needs no network.
		Verify: []string{"mod", "edit", "-require=example.com/dep@v1.0.0"},
	}
	if err := result.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if after := recorded(); after == before {
		t.Fatalf("the %s baseline was not refreshed although the run rewrote it", goModPath)
	}
	if drift := mustLoad(t, dir).Drift(dir); len(drift) != 0 {
		t.Fatalf("drift after a run that rewrote the module file: %+v", drift)
	}
}
