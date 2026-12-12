package scaffold

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Xwudao/weld/internal/project"
	"github.com/Xwudao/weld/internal/template"
)

// Create plans a new project from the base capability.
func Create(req Request) (*Result, error) {
	if strings.TrimSpace(req.Name) == "" {
		return nil, errors.New("project name is required")
	}
	target := filepath.Join(req.Dir, req.Name)
	if _, err := os.Lstat(target); err == nil {
		return nil, &project.ConflictError{Path: target, Reason: "already exists"}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	base, err := req.Catalog.Get("base")
	if err != nil {
		return nil, err
	}
	if base.Kind != template.KindBase {
		return nil, fmt.Errorf("capability %q is not a base scaffold", base.Name)
	}

	module := req.Module
	if module == "" {
		module = "example.com/" + req.Name
	}
	vars := template.Vars{Name: req.Name, Module: module, Version: base.Version}
	manifest := project.NewManifest(req.Name, module, req.Version)
	manifest.Base = project.CapabilityRef{Name: base.Name, Version: base.Version}

	var operations []project.Operation
	for _, file := range base.Files {
		content, err := base.ReadFile(file)
		if err != nil {
			return nil, err
		}
		rendered := template.Render(content, vars)
		operations = append(operations, project.Operation{Path: file.Path, Content: rendered})
		manifest.SetFile(file.Path, base.Name, base.RoleOf(file.Path), rendered)
	}

	encoded, err := manifest.Encode()
	if err != nil {
		return nil, err
	}
	operations = append(operations, project.Operation{Path: project.ManifestName, Content: encoded})

	return &Result{Dir: target, Operations: operations, Capability: base, NewDir: true}, nil
}

// CreateWith plans a new project with additive capabilities installed on top of
// the base, as one plan: `weld new <name> --with http,db` is `weld new` followed
// by `weld add http db`, except that nothing is written until the whole plan is
// built and a failure leaves no directory behind.
//
// The add half is planned by the same code as `weld add`, which reads the
// project it extends. The base project is therefore materialized in a private
// temporary directory — never the target — the add is planned against it, and
// the two operation lists are merged so each path is written once with its final
// content. Naming capabilities is an explicit request for the set, so their
// requirements are installed as with `weld add a b`.
func CreateWith(req Request, names ...string) (*Result, error) {
	base, err := Create(req)
	if err != nil || len(names) == 0 {
		return base, err
	}
	// Resolve the names before materializing anything, so a typo fails fast.
	if _, err := requestedCapabilities(req.Catalog, names); err != nil {
		return nil, err
	}

	scratch, err := os.MkdirTemp("", "weld-new-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	staged := filepath.Join(scratch, req.Name)
	if err := project.Apply(staged, base.Operations); err != nil {
		return nil, fmt.Errorf("stage base project: %w", err)
	}
	addReq := req
	addReq.Dir = staged
	addReq.WithDependencies = true
	added, err := Add(addReq, names...)
	if err != nil {
		return nil, err
	}

	result := &Result{
		Dir:          base.Dir,
		Operations:   mergeOperations(base.Operations, added.Operations),
		Capability:   base.Capability,
		Installed:    added.Installed,
		Notes:        added.Notes,
		GenerateLoom: added.GenerateLoom,
		DIPackage:    added.DIPackage,
		GenerateSQLC: added.GenerateSQLC,
		SQLCOutputs:  added.SQLCOutputs,
		Verify:       req.Verify,
		NewDir:       true,
	}
	return result, nil
}

// mergeOperations folds a later plan over an earlier one for a directory that
// does not exist yet: a path the later plan rewrites keeps its final content, a
// path it deletes is never written, and every write is a create, since nothing
// is on disk to overwrite. Paths keep the order they were first planned in.
func mergeOperations(earlier, later []project.Operation) []project.Operation {
	index := make(map[string]int, len(earlier)+len(later))
	var merged []project.Operation
	for _, operation := range append(append([]project.Operation{}, earlier...), later...) {
		operation.Overwrite = false
		operation.Expected = nil // the staged base does not exist in the new directory
		if i, ok := index[operation.Path]; ok {
			merged[i] = operation
			continue
		}
		index[operation.Path] = len(merged)
		merged = append(merged, operation)
	}
	kept := merged[:0]
	for _, operation := range merged {
		if !operation.Delete {
			kept = append(kept, operation)
		}
	}
	return kept
}
