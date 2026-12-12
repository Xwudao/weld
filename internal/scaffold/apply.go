package scaffold

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Xwudao/weld/internal/loomgen"
	"github.com/Xwudao/weld/internal/project"
)

// Apply writes the planned result. When the plan changes the dependency graph it
// also regenerates the Loom initializer; if generation, the manifest refresh or
// the post-apply check fails, the whole plan is rolled back, so a project is
// never left with a graph that does not match its generated code, a manifest
// that does not match the files, or code that does not build.
func (r *Result) Apply() (err error) {
	if len(r.Operations) == 0 && !r.GenerateLoom {
		return nil
	}
	if r.NewDir {
		// Claim the leaf atomically. A separate stat and MkdirAll would let two
		// creators both install cleanup handlers for the same directory.
		if err := os.MkdirAll(filepath.Dir(r.Dir), 0o755); err != nil {
			return fmt.Errorf("create project parent: %w", err)
		}
		if err := os.Mkdir(r.Dir, 0o755); err != nil {
			if errors.Is(err, os.ErrExist) {
				return &project.ConflictError{Path: r.Dir, Reason: "already exists"}
			}
			return fmt.Errorf("create project directory: %w", err)
		}
		// A snapshot rollback restores files but leaves the directories they
		// created; a directory this plan created is removed whole instead.
		defer func() {
			if err != nil {
				if removeErr := os.RemoveAll(r.Dir); removeErr != nil {
					err = fmt.Errorf("%w (removing %s also failed: %v)", err, r.Dir, removeErr)
				}
			}
		}()
	}
	// RefreshManifest may rewrite weld.json even without a manifest operation.
	paths := []string{project.ManifestName}
	if r.GenerateSQLC || r.GenerateLoom || len(r.Verify) > 0 {
		paths = append(paths, goModPath, goSumPath)
	}
	if r.GenerateLoom {
		paths = append(paths, filepath.Join(r.DIPackage, "loom_gen.go"))
	}
	if r.GenerateSQLC {
		// sqlc rewrites every file in its output directory, so all of them are
		// captured, plus the files this run is expected to create and whatever
		// already sits beside them (a codegen plugin writes its own directory).
		// Loading the generated packages may also settle go.mod and go.sum.
		dirs := []string{sqlcOutputDir}
		for _, output := range r.SQLCOutputs {
			if dir := path.Dir(output); !slices.Contains(dirs, dir) {
				dirs = append(dirs, dir)
			}
		}
		for _, dir := range dirs {
			existing, err := filesIn(r.Dir, dir)
			if err != nil {
				return err
			}
			paths = append(paths, existing...)
		}
		paths = append(paths, r.SQLCOutputs...)
	}
	tx, err := project.Begin(r.Dir, r.Operations, paths)
	if err != nil {
		return err
	}
	defer func() { err = tx.Finish(err) }()

	// Even the before-check runs with -mod=mod. If preflight or writing
	// fails, only restore its actual edits, never the entire unstarted plan.
	var before []string
	// A new project has no existing diagnostics. Running Go in its empty
	// directory could instead discover and modify a parent module.
	if len(r.Verify) > 0 && !r.NewDir {
		if output, err := goCheck(r.Dir, r.Verify); err != nil {
			before = diagnosticLines(output)
			r.Notes = append(r.Notes, fmt.Sprintf(
				"the project already fails `go %s` before this change; only a diagnostic this upgrade introduces is treated as a failure:\n%s",
				strings.Join(r.Verify, " "), strings.TrimSpace(string(output))))
		}
		for _, name := range []string{goModPath, goSumPath} {
			if tx.Changed(name) {
				tx.Track(name)
			}
		}
	}
	if r.preflight != nil {
		if err := r.preflight(); err != nil {
			return err
		}
	}
	if err := tx.Write(); err != nil {
		return err
	}
	tx.Track(paths...)
	// sqlc runs before Loom: Loom loads the packages it wires, and those packages
	// call the code sqlc generates. Its output is deliberately not recorded in the
	// manifest — like `weld gen sqlc`, it belongs to the generator.
	if r.GenerateSQLC {
		if err := runSQLC(r.Dir); err != nil {
			return err
		}
	}
	var generated []string
	if r.GenerateLoom {
		if err := loomgen.Generate(r.Dir, r.DIPackage); err != nil {
			return err
		}
		generated = append(generated, path.Join(r.DIPackage, "loom_gen.go"))
	}
	if len(r.Verify) > 0 {
		output, err := goCheck(r.Dir, r.Verify)
		if err != nil {
			if introduced := newDiagnostics(before, output); len(introduced) > 0 {
				return fmt.Errorf("go %s: %w\n%s",
					strings.Join(r.Verify, " "), err, strings.Join(introduced, "\n"))
			}
			r.Notes = append(r.Notes, fmt.Sprintf(
				"`go %s` still fails after this change, with the same diagnostics as before it, so the upgrade was kept",
				strings.Join(r.Verify, " ")))
		}
	}
	// The generator and the check both run with -mod=mod, so they may rewrite the
	// module files as they resolve the module graph. Decide only here, after every
	// step that can write them: a check that pulls in a new test-only dependency
	// changes go.mod after the files were written, and refreshing too early leaves
	// a baseline that reports the toolchain's own edit as drift. Record only a
	// file this run actually changed, because refreshing a file weld did not write
	// absorbs the project's own edit into the baseline `weld upgrade` trusts.
	if r.GenerateLoom || r.GenerateSQLC || len(r.Verify) > 0 {
		for _, name := range []string{goModPath, goSumPath} {
			if tx.Changed(name) {
				generated = append(generated, name)
			}
		}
	}
	if err := project.RefreshManifest(r.Dir, generated...); err != nil {
		return fmt.Errorf("refresh manifest: %w", err)
	}
	for _, dir := range r.pruneDirs {
		// Never remove a directory recursively: a new file may have appeared
		// while the generators were running.
		if info, err := removalStat(r.Dir, dir); err == nil && info.IsDir() {
			if err := os.Remove(filepath.Join(r.Dir, dir)); err != nil && !errors.Is(err, os.ErrNotExist) {
				r.Notes = append(r.Notes, fmt.Sprintf("kept directory %s: %v", dir, err))
			}
		}
	}
	return nil
}
