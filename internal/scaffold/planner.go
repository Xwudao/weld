package scaffold

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"

	"github.com/Xwudao/weld/internal/httpcontract"
	"github.com/Xwudao/weld/internal/migration"
	"github.com/Xwudao/weld/internal/project"
	"github.com/Xwudao/weld/internal/template"
)

// planner accumulates one `weld add` plan. It renders capability payloads and,
// for `weld add module`, module payloads, tracking which paths are already
// planned so a later payload can patch a file an earlier one produced and no
// path is written twice.
type planner struct {
	req      Request
	manifest *project.Manifest
	result   *Result
	// planned holds the content a file will have once this plan is applied.
	planned map[string][]byte
	// index maps a planned path to its operation, so a later payload replacing
	// the same file updates it in place.
	index map[string]int
	// present is the installed capability set guards and the DI graph are
	// rendered against. It starts from the manifest and grows as dependencies are
	// planned, so a capability's conditional payload follows the set that will
	// exist once the plan is applied.
	present map[string]bool
	// initial is the installed set before this plan. The exclusive-group check
	// distinguishes "already installed" from "conflicts within this request" by
	// it, so the error names the right cause.
	initial      map[string]bool
	initialPages int
	// migrations allocates goose versions per migration directory, created on
	// first use so a plan that ships no migration never reads the project.
	migrations map[string]*migration.Allocator
}

func newPlanner(req Request, manifest *project.Manifest, result *Result) *planner {
	present := installedSet(manifest)
	initial := make(map[string]bool, len(present))
	for name := range present {
		initial[name] = true
	}
	return &planner{
		req:          req,
		manifest:     manifest,
		result:       result,
		planned:      map[string][]byte{},
		index:        map[string]int{},
		present:      present,
		initial:      initial,
		initialPages: len(manifest.Pages),
	}
}

// checkExclusive rejects installing a capability whose exclusive group another
// capability already claims. The peer is looked up in the catalog, so an old
// manifest that recorded `web` before the group was declared still conflicts
// with `inertia`, and the check applies to every group, not a hard-coded pair.
// Planning writes nothing, so a conflict found after a dependency was planned
// still leaves the project untouched.
func (p *planner) checkExclusive(capability *template.Capability) error {
	if capability.ExclusiveGroup == "" {
		return nil
	}
	peers, err := p.req.Catalog.CapabilitiesInGroup(capability.ExclusiveGroup)
	if err != nil {
		return err
	}
	for _, peer := range peers {
		if peer.Name == capability.Name || !p.present[peer.Name] {
			continue
		}
		if p.initial[peer.Name] {
			return fmt.Errorf("cannot add %q: %s capability %q is already installed", capability.Name, capability.ExclusiveGroup, peer.Name)
		}
		return fmt.Errorf("cannot add %q: %s capability %q conflicts with it; install only one capability in the %q group", capability.Name, capability.ExclusiveGroup, peer.Name, capability.ExclusiveGroup)
	}
	return nil
}

// upsert records an operation, replacing an existing operation for the same path.
func (p *planner) upsert(operation project.Operation) {
	if i, ok := p.index[operation.Path]; ok {
		// A second patch consumes planned bytes, not the original disk content.
		operation.Expected = p.result.Operations[i].Expected
		operation.Overwrite = p.result.Operations[i].Overwrite
		p.result.Operations[i] = operation
		return
	}
	if operation.Path == project.ManifestName {
		operation.Expected = &project.Precondition{Exists: true, SHA256: p.manifest.LoadedSHA256}
	}
	p.index[operation.Path] = len(p.result.Operations)
	p.result.Operations = append(p.result.Operations, operation)
}

// planNewFile plans a file that must not already exist. A path planned twice by
// two payloads, and a path that exists without weld owning it, are both
// conflicts, so a user file is never overwritten.
func (p *planner) planNewFile(path, capability, source string, role project.Role, content []byte) error {
	if _, exists := p.planned[path]; exists {
		return &project.ConflictError{Path: path, Reason: "planned by another capability"}
	}
	if _, err := os.Stat(filepath.Join(p.req.Dir, path)); err == nil {
		return &project.ConflictError{Path: path, Reason: "unmanaged file already exists"}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	p.planned[path] = content
	p.upsert(project.Operation{Path: path, Content: content})
	p.manifest.SetPayloadFile(path, capability, source, role, content)
	return nil
}

// payloadPath returns the project path for a capability file.
//
// A versioned file (a goose migration) gets a version allocated now, so an
// installed capability never writes a migration that sorts before one the project
// already has; every other file keeps its declared path.
func (p *planner) payloadPath(capability string, file template.File) (string, error) {
	if !file.Versioned {
		return file.Path, nil
	}
	dir := path.Dir(file.Path)
	// A migration with the payload's own name already in the project is not weld's
	// to duplicate: the same schema change is probably applied already, and a second
	// migration that creates the same table would fail when goose runs it.
	matches, err := filepath.Glob(filepath.Join(p.req.Dir, dir, "*_"+path.Base(file.Path)))
	if err != nil {
		return "", fmt.Errorf("inspect %s: %w", dir, err)
	}
	if len(matches) > 0 {
		existing, err := filepath.Rel(p.req.Dir, matches[0])
		if err != nil {
			existing = matches[0]
		}
		return "", &project.ConflictError{
			Path:   existing,
			Reason: fmt.Sprintf("a migration named %s already exists; capability %q would run the same change again, so move or remove it first", path.Base(file.Path), capability),
		}
	}
	if p.migrations == nil {
		p.migrations = map[string]*migration.Allocator{}
	}
	allocator, ok := p.migrations[dir]
	if !ok {
		allocator = migration.NewAllocator(filepath.Join(p.req.Dir, dir), p.req.Now)
		p.migrations[dir] = allocator
	}
	version, err := allocator.Next()
	if err != nil {
		return "", fmt.Errorf("read %s: %w", dir, err)
	}
	return file.ProjectPath(migration.Format(version)), nil
}

// finish renders the dependency graph for the resulting installed set and
// writes the manifest.
func (p *planner) finish() error {
	if len(p.manifest.Pages) != p.initialPages && p.manifest.UsesInertia() {
		op, err := httpcontract.PlanRoutes(p.req.Dir, p.manifest, p.planned)
		if err != nil {
			return err
		}
		if op != nil {
			p.upsert(*op)
		}
	}
	// Before regenerating the graph, make sure the stable provider seams it will
	// reference in its own package exist: a project scaffolded by an older weld
	// (or one adding a module) may lack a file a newer weld introduced, and
	// regenerating di.go without it would not compile.
	if err := p.restoreMissingDIFiles(); err != nil {
		return err
	}
	if err := reconcileDI(p.req, p.manifest, p.present, p.planned, p.upsert, p.result); err != nil {
		return err
	}
	return p.writeManifest()
}

// writeManifest records the manifest as a planned write, without touching the
// dependency graph. It is finish for a plan (such as an enum) that does not
// affect the graph. An unchanged manifest plans nothing, so a repeat run stays a
// no-op while a manifest that gained an entry is still written.
func (p *planner) writeManifest() error {
	encoded, err := p.manifest.Encode()
	if err != nil {
		return err
	}
	if planned, ok := p.planned[project.ManifestName]; ok {
		if bytes.Equal(planned, encoded) {
			return nil
		}
	} else if current, err := os.ReadFile(filepath.Join(p.req.Dir, project.ManifestName)); err == nil && bytes.Equal(current, encoded) {
		return nil
	}
	p.planned[project.ManifestName] = encoded
	p.upsert(project.Operation{Path: project.ManifestName, Content: encoded, Overwrite: true})
	return nil
}
