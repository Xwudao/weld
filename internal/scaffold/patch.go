package scaffold

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Xwudao/weld/internal/project"
	"github.com/Xwudao/weld/internal/semver"
	"github.com/Xwudao/weld/internal/template"
)

// goVersionMarker is the go.mod region holding the go directive. Capabilities
// replace it to raise the project's toolchain floor.
const goVersionMarker = "goversion"

// keepsGoFloor reports whether the go directive already in original's
// goversion region is at least the one snippet declares. Several capabilities
// replace that region with their own floor, so without this check whichever
// was installed last would decide the floor, and installing a capability that
// needs an older Go could lower the directive below what another one requires.
// A region without a go directive is replaced as usual.
func keepsGoFloor(original, snippet []byte) (bool, error) {
	regions, _, err := project.MarkerRegions(original)
	if err != nil {
		return false, err
	}
	body, ok := regions[goVersionMarker]
	if !ok {
		return false, nil
	}
	current, ok := goDirective(body)
	if !ok {
		return false, nil
	}
	wanted, ok := goDirective(strings.Split(string(snippet), "\n"))
	if !ok {
		return false, fmt.Errorf("the %s snippet declares no go directive", goVersionMarker)
	}
	order, err := semver.Compare(current, wanted)
	if err != nil {
		return false, fmt.Errorf("compare go directives %q and %q: %w", current, wanted, err)
	}
	return order >= 0, nil
}

// goDirective returns the version of the first go directive among lines.
func goDirective(lines []string) (string, bool) {
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "go" {
			return fields[1], true
		}
	}
	return "", false
}

// planMarker inserts a snippet into the named marker region of a managed file,
// keyed by capability for idempotency. It is the dynamic counterpart of
// applyPatch for a per-name addition that has no capability payload: the snippet
// is built in code and recorded under owner.
func (p *planner) planMarker(path, marker, capability, owner string, role project.Role, snippet []byte) error {
	original, bootstrapped, err := patchTarget(p.req.Dir, template.Patch{Path: path, Marker: marker}, p.planned, p.manifest)
	if err != nil {
		return err
	}
	updated, already, err := project.PatchMarker(original, marker, capability, snippet)
	if err != nil {
		return &project.ConflictError{Path: path, Reason: err.Error()}
	}
	if already && !bootstrapped {
		return nil
	}
	p.planned[path] = updated
	p.upsert(project.Operation{Path: path, Content: updated, Overwrite: true, Expected: project.Expect(original, !bootstrapped)})
	p.manifest.SetFile(path, owner, role, updated)
	return nil
}

// applyPatch inserts one capability's snippet at a marker region, leaving every
// byte outside it untouched. A restored file is written even when the region
// already carries this capability's sentinel, because the file was absent, so
// skipping the write would leave it missing.
func (p *planner) applyPatch(capability *template.Capability, patch template.Patch, vars template.Vars) error {
	original, bootstrapped, err := patchTarget(p.req.Dir, patch, p.planned, p.manifest)
	if err != nil {
		return err
	}
	snippet, err := capability.ReadPatch(patch)
	if err != nil {
		return err
	}
	rendered := template.Render(snippet, vars)
	if patch.Path == goModPath && patch.Marker == goVersionMarker && patch.Mode == "replace" {
		keep, err := keepsGoFloor(original, rendered)
		if err != nil {
			return &project.ConflictError{Path: patch.Path, Reason: err.Error()}
		}
		if keep {
			return nil
		}
	}
	var updated []byte
	var already bool
	if patch.Mode == "replace" {
		updated, err = project.ReplaceMarker(original, patch.Marker, rendered)
	} else {
		updated, already, err = project.PatchMarker(original, patch.Marker, capability.Name, rendered)
	}
	if err != nil {
		return &project.ConflictError{Path: patch.Path, Reason: err.Error()}
	}
	if already && !bootstrapped {
		return nil
	}
	p.planned[patch.Path] = updated
	p.upsert(project.Operation{Path: patch.Path, Content: updated, Overwrite: true, Expected: project.Expect(original, !bootstrapped)})
	// A patch extends a file another capability ships, so it records the new
	// content without claiming ownership: the manifest keeps the shipping
	// capability and its declared role, and only the hash moves.
	p.manifest.SetPatchedFile(patch.Path, capability.Name, p.payloadRole(patch.Path), updated)
	return nil
}

// patchTarget returns the content of an extension point file as it will be once
// this plan is applied. It prefers a file already planned in this run so a
// capability can patch a file an earlier capability just planned. It refuses to
// patch a file weld does not manage, so user-owned files are never modified.
//
// A missing target the manifest still records as weld-managed is the fresh-clone
// case: a git-ignored file such as config.yml is legitimately absent while its
// committed example remains. When the patch declares a bootstrap source the
// target is restored from it, and the second return reports that the file must
// be written even if the patch itself turns out to be a no-op.
func patchTarget(root string, patch template.Patch, planned map[string][]byte, manifest *project.Manifest) (content []byte, bootstrapped bool, err error) {
	if content, ok := planned[patch.Path]; ok {
		return content, false, nil
	}
	if _, statErr := os.Stat(filepath.Join(root, patch.Path)); statErr != nil {
		if !errors.Is(statErr, os.ErrNotExist) {
			return nil, false, statErr
		}
		if patch.Bootstrap == "" {
			return nil, false, &project.ConflictError{Path: patch.Path, Reason: "extension point file is missing"}
		}
		restored, err := bootstrapContent(root, patch.Path, patch, manifest)
		if err != nil {
			return nil, false, err
		}
		return restored, true, nil
	}
	if !manifest.Owns(patch.Path) {
		return nil, false, &project.ConflictError{Path: patch.Path, Reason: "extension point file is not managed by weld"}
	}
	content, err = os.ReadFile(filepath.Join(root, patch.Path))
	if err != nil {
		return nil, false, err
	}
	return content, false, nil
}

// bootstrapContent restores a missing, weld-managed patch target from the
// tracked source the patch declares (config.yml from config.example.yml).
//
// The source must be weld-managed and must carry the target's extension point;
// anything else is an actionable error rather than a silent default, so a fresh
// clone either restores the local file or names exactly how to. The absent local
// file has no content to preserve by definition, so a bootstrap can never clobber
// a local value or comment.
func bootstrapContent(root, path string, patch template.Patch, manifest *project.Manifest) ([]byte, error) {
	if !manifest.Owns(path) {
		return nil, &project.ConflictError{Path: path, Reason: "missing extension point file is not managed by weld"}
	}
	if !manifest.Owns(patch.Bootstrap) {
		return nil, &project.ConflictError{Path: path, Reason: fmt.Sprintf(
			"is missing and cannot be restored: %s is not managed by weld", patch.Bootstrap)}
	}
	content, err := os.ReadFile(filepath.Join(root, patch.Bootstrap))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, &project.ConflictError{Path: path, Reason: fmt.Sprintf(
				"is missing and cannot be restored: %s is not present (restore it with: git checkout %s)",
				patch.Bootstrap, patch.Bootstrap)}
		}
		return nil, err
	}
	if !project.HasMarkerRegion(content, patch.Marker) {
		return nil, &project.ConflictError{Path: path, Reason: fmt.Sprintf(
			"is missing and cannot be restored: %s has no weld:%s:begin/%s:end region (restore it with: git checkout %s)",
			patch.Bootstrap, patch.Marker, patch.Marker, patch.Bootstrap)}
	}
	return content, nil
}
