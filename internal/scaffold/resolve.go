package scaffold

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"

	"github.com/Xwudao/weld/internal/project"
	"github.com/Xwudao/weld/internal/semver"
	"github.com/Xwudao/weld/internal/template"
)

// ResolveResult is a planned `weld upgrade resolve`.
type ResolveResult struct {
	*Result
	// Resolved lists the pending changes the plan accepts.
	Resolved []project.PendingChange
}

// Resolve plans accepting pending upgrade changes: the project has folded weld's
// change into a file (or decided not to), and the record should say so.
//
// Accepting a seam or a modified payload file moves its recorded baseline to the
// version this weld ships, so the next upgrade diffs from there instead of
// reporting the same change again. When the project file differs from that
// version — the usual case for a seam the project customised — the accepted
// version is kept under BaselineDir, because it is the base the next upgrade's
// three-way view needs and nothing else holds it. A retired file the project
// keeps becomes its own and leaves the manifest; a deleted file stays recorded,
// so it is still never resurrected.
//
// A path that already holds the version this weld ships has nothing to fold: a
// project that applied a payload change by hand — sometimes it has to, because a
// planned write depends on it — can still accept the baseline, so the next
// upgrade diffs from the right place instead of reporting the same file as
// modified forever.
//
// A file that still carries merge conflict markers is refused. A pending change
// whose capability is behind this weld is refused too: `weld upgrade` has to move
// the capability first, or the accepted version would not be what this weld
// ships. paths selects changes by project path; all selects every pending one.
func Resolve(req Request, paths []string, all bool) (*ResolveResult, error) {
	manifest, err := project.Load(req.Dir)
	if err != nil {
		return nil, err
	}
	selected, settled, err := selectPending(manifest, paths, all)
	if err != nil {
		return nil, err
	}
	result := &Result{Dir: req.Dir}
	resolved := &ResolveResult{Result: result}
	if len(selected) == 0 && len(settled) == 0 {
		result.Notes = append(result.Notes, "No pending upgrade changes to resolve.")
		return resolved, nil
	}

	p := newPlanner(req, manifest, result)
	shared := patchedPaths(req.Catalog, p.present)
	shippers := pathShippers(req.Catalog, p.present)
	for _, change := range selected {
		capability, err := req.Catalog.Get(change.Capability)
		if err != nil {
			// The capability left the catalog; there is nothing left to accept.
			manifest.RemovePending(change.Path, change.Marker)
			resolved.Resolved = append(resolved.Resolved, change)
			continue
		}
		if newer, err := semver.IsNewer(capability.Version, manifest.CapabilityVersion(capability.Name)); err != nil {
			return nil, fmt.Errorf("capability %q: %w", capability.Name, err)
		} else if newer {
			return nil, fmt.Errorf("%s: capability %q is behind this weld; run weld upgrade before resolving its changes", change.Path, capability.Name)
		}

		switch change.Reason {
		case ReasonSeam, ReasonModified:
			advisory, err := p.pendingAdvisory(capability, change, shared, shippers)
			if err != nil {
				return nil, err
			}
			if advisory.Reason == ReasonOrphanedRegion {
				return nil, fmt.Errorf("%s: %s", change.Path, advisory.Detail)
			}
			if advisory.Target != "" {
				if err := p.acceptTarget(change.Path, []byte(advisory.Target), advisory.Role); err != nil {
					return nil, err
				}
			}
		case ReasonRetired:
			// The project keeps the file as its own (or already deleted it).
			if manifest.Owns(change.Path) {
				manifest.RemoveFile(change.Path)
			}
		}
		manifest.RemovePending(change.Path, change.Marker)
		resolved.Resolved = append(resolved.Resolved, change)
	}
	for _, target := range settled {
		change, err := p.acceptSettled(target, shared, shippers)
		if err != nil {
			return nil, err
		}
		manifest.RemovePending(change.Path, change.Marker)
		resolved.Resolved = append(resolved.Resolved, change)
	}
	if err := p.writeManifest(); err != nil {
		return nil, err
	}
	return resolved, nil
}

// acceptSettled records the shipped version as the baseline of a file that
// already holds it.
//
// It is the counterpart of a folded advisory: the project reached the shipped
// content itself, so only the record has to move. A file that does not match the
// shipped version is refused, because accepting it would hide a change the
// project has not read.
func (p *planner) acceptSettled(target string, shared map[string]bool, shippers map[string]string) (project.PendingChange, error) {
	entry, ok := p.manifest.FileEntry(target)
	if !ok {
		return project.PendingChange{}, fmt.Errorf("%s is not a managed file", target)
	}
	name := entry.Capability
	if name == "" {
		name = shippers[target]
	}
	capability, err := p.req.Catalog.Get(name)
	if err != nil {
		return project.PendingChange{}, fmt.Errorf("%s: capability %q is not shipped by this weld", target, name)
	}
	file, ok := capability.FileFor(target)
	if !ok {
		return project.PendingChange{}, fmt.Errorf("%s is not shipped by capability %q", target, name)
	}
	if newer, err := semver.IsNewer(capability.Version, p.manifest.CapabilityVersion(name)); err != nil {
		return project.PendingChange{}, fmt.Errorf("capability %q: %w", name, err)
	} else if newer {
		return project.PendingChange{}, fmt.Errorf("%s: capability %q is behind this weld; run weld upgrade before resolving its changes", target, name)
	}
	vars := template.Vars{Name: p.manifest.Name, Module: p.manifest.Module, Version: capability.Version}
	assessed, err := p.assess(capability, file, target, vars, shared)
	if err != nil {
		return project.PendingChange{}, err
	}
	if assessed.advisory != nil && !assessed.advisory.Settled {
		return project.PendingChange{}, fmt.Errorf("%s: %s", target, assessed.advisory.Detail)
	}
	if !assessed.exists || !bytes.Equal(assessed.onDisk, assessed.target) {
		return project.PendingChange{}, &project.ConflictError{Path: target, Reason: "the file does not hold the version this weld ships; fold the change, then run weld upgrade resolve"}
	}
	if err := p.acceptTarget(target, assessed.target, assessed.role); err != nil {
		return project.PendingChange{}, err
	}
	return project.PendingChange{Path: target, Capability: capability.Name, Reason: ReasonSettled}, nil
}

// acceptTarget records target as the baseline of a project file and keeps a copy
// of it when the file differs. A file that still holds conflict markers has not
// been merged yet, so it is refused rather than recorded as done.
func (p *planner) acceptTarget(file string, target []byte, role project.Role) error {
	onDisk, err := os.ReadFile(filepath.Join(p.req.Dir, file))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if project.HasConflictMarkers(onDisk) {
		return &project.ConflictError{Path: file, Reason: "the file still contains merge conflict markers; finish the merge before resolving it"}
	}
	entry, ok := p.manifest.FileEntry(file)
	if !ok {
		return nil
	}
	if entry.Role != "" {
		role = entry.Role
	}
	p.manifest.SetPayloadFile(file, entry.Capability, "", role, target)
	operation, needed, err := baselineOperation(p.req.Dir, file, target, onDisk)
	if err != nil {
		return err
	}
	if needed {
		p.upsert(operation)
	}
	return nil
}

// selectPending splits the paths a resolve names into pending changes and paths
// with nothing pending.
//
// A path with nothing pending is not an error by itself: it may already hold the
// version this weld ships, which the caller accepts as a baseline refresh. The
// caller validates the leftover paths, so a typo still fails, with the reason
// that actually applies.
func selectPending(manifest *project.Manifest, paths []string, all bool) ([]project.PendingChange, []string, error) {
	if all {
		return append([]project.PendingChange(nil), manifest.Pending...), nil, nil
	}
	if len(paths) == 0 {
		return nil, nil, errors.New("name the files to resolve, or pass --all")
	}
	var selected []project.PendingChange
	var settled []string
	seen := map[project.PendingChange]bool{}
	for _, requested := range paths {
		clean := path.Clean(filepath.ToSlash(requested))
		found := false
		for _, change := range manifest.Pending {
			if change.Path != clean {
				continue
			}
			found = true
			if !seen[change] {
				seen[change] = true
				selected = append(selected, change)
			}
		}
		if !found {
			settled = append(settled, clean)
		}
	}
	return selected, settled, nil
}
