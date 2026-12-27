package scaffold

import (
	"slices"

	"github.com/Xwudao/weld/internal/project"
	"github.com/Xwudao/weld/internal/template"
)

// installCapability plans one capability's files and patches, then records it.
func (p *planner) installCapability(capability *template.Capability) error {
	if err := p.checkExclusive(capability); err != nil {
		return err
	}
	p.present[capability.Name] = true
	vars := template.Vars{Name: p.manifest.Name, Module: p.manifest.Module, Version: capability.Version}
	for _, file := range capability.Files {
		if !entryApplies(p.present, file.When, file.WhenAbsent) {
			continue
		}
		content, err := capability.ReadFile(file)
		if err != nil {
			return err
		}
		rendered := template.Render(content, vars)
		role := file.Role
		if role == "" {
			role = project.RolePayload
		}
		target, err := p.payloadPath(capability.Name, file)
		if err != nil {
			return err
		}
		if err := p.planNewFile(target, capability.Name, file.Source, role, rendered); err != nil {
			return err
		}
	}
	for _, patch := range capability.Patches {
		if !entryApplies(p.present, patch.When, patch.WhenAbsent) {
			continue
		}
		if err := p.applyPatch(capability, patch, vars); err != nil {
			return err
		}
	}
	p.manifest.AddCapability(project.CapabilityRef{Name: capability.Name, Version: capability.Version})
	// A capability that ships page groups records them like `weld add page` does,
	// so the regenerated graph mounts them with no per-capability special case.
	for _, page := range capability.Pages {
		if !p.manifest.HasPage(page.Name) {
			p.manifest.AddPage(project.PageRef{Name: page.Name, Version: page.Version})
		}
	}
	if len(capability.Generates) > 0 {
		p.result.GenerateSQLC = true
		for _, output := range capability.Generates {
			if !slices.Contains(p.result.SQLCOutputs, output) {
				p.result.SQLCOutputs = append(p.result.SQLCOutputs, output)
			}
		}
	}
	for _, note := range capability.PostInstall {
		p.result.Notes = append(p.result.Notes, string(template.Render([]byte(note), vars)))
	}
	p.result.Installed = append(p.result.Installed, capability.Name)
	return nil
}

// payloadRole returns the role the capability that ships target declares for it,
// so a marker patch records a shared file as its owner declares it (the Makefile
// stays a seam) instead of flattening every patch target into RolePatched. A
// target no installed capability ships is a patch-only file, which is patched.
func (p *planner) payloadRole(target string) project.Role {
	names, err := p.req.Catalog.Names()
	if err != nil {
		return project.RolePatched
	}
	for _, name := range names {
		if !p.present[name] {
			continue
		}
		capability, err := p.req.Catalog.Get(name)
		if err != nil {
			continue
		}
		if file, ok := capability.FileFor(target); ok {
			if file.Role == "" {
				return project.RolePayload
			}
			return file.Role
		}
	}
	return project.RolePatched
}
