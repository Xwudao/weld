package scaffold

import (
	"fmt"

	"github.com/Xwudao/weld/internal/project"
	"github.com/Xwudao/weld/internal/template"
)

// containsCapability reports whether order already includes name.
func containsCapability(order []*template.Capability, name string) bool {
	for _, capability := range order {
		if capability.Name == name {
			return true
		}
	}
	return false
}

// selected returns the set of capability names in order, so a later installOrder
// call does not plan one twice.
func selected(order []*template.Capability) map[string]bool {
	names := make(map[string]bool, len(order))
	for _, capability := range order {
		names[capability.Name] = true
	}
	return names
}

// installOrder returns the capabilities to install for requested, dependencies
// first. A capability already recorded in the manifest, already selected by an
// earlier root in this plan, or reached twice is skipped. selected is shared
// across the roots of one plan so a capability that satisfies two of them is
// planned once. requested is appended last so a dependency install never
// obscures it.
func installOrder(catalog *template.Catalog, manifest *project.Manifest, requested *template.Capability, selected map[string]bool) ([]*template.Capability, error) {
	var order []*template.Capability
	visited := map[string]bool{}
	var visit func(capability *template.Capability) error
	visit = func(capability *template.Capability) error {
		if manifest.HasCapability(capability.Name) || selected[capability.Name] || visited[capability.Name] {
			return nil
		}
		visited[capability.Name] = true
		for _, required := range capability.Requires {
			dependency, err := catalog.Get(required)
			if err != nil {
				return fmt.Errorf("capability %q requires %q: %w", capability.Name, required, err)
			}
			if err := visit(dependency); err != nil {
				return err
			}
		}
		order = append(order, capability)
		selected[capability.Name] = true
		return nil
	}
	if err := visit(requested); err != nil {
		return nil, err
	}
	return order, nil
}

// installedSet returns the capabilities already recorded in the manifest.
func installedSet(manifest *project.Manifest) map[string]bool {
	present := map[string]bool{manifest.Base.Name: true}
	for _, capability := range manifest.Capabilities {
		present[capability.Name] = true
	}
	return present
}

// entryApplies reports whether a conditional payload entry applies to the
// installed capability set. An empty guard always applies.
func entryApplies(present map[string]bool, when, whenAbsent []string) bool {
	for _, name := range when {
		if !present[name] {
			return false
		}
	}
	for _, name := range whenAbsent {
		if present[name] {
			return false
		}
	}
	return true
}
