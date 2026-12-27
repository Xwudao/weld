package scaffold

import (
	"bytes"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Xwudao/weld/internal/project"
	"github.com/Xwudao/weld/internal/template"
)

// reconcileInstalled re-renders the generated dependency graph for an unchanged
// installed set, so `weld add <installed>` refreshes a project whose generated
// files were written by an older weld. It returns without writing anything when
// the rendered graph already matches what is on disk, so a repeat add stays a
// no-op.
func reconcileInstalled(req Request, manifest *project.Manifest, result *Result) error {
	p := newPlanner(req, manifest, result)
	if err := p.restoreMissingDIFiles(); err != nil {
		return err
	}
	if err := reconcileDI(req, manifest, p.present, p.planned, p.upsert, result); err != nil {
		return err
	}
	if len(result.Operations) == 0 {
		return nil
	}
	encoded, err := manifest.Encode()
	if err != nil {
		return err
	}
	p.upsert(project.Operation{Path: project.ManifestName, Content: encoded, Overwrite: true})
	return nil
}

// restoreMissingDIFiles plans a capability's generated-package Go provider
// seam that is absent on disk.
//
// The regenerated graph references the stable seams by name (for example the
// loom capability's projectModule in internal/di/providers.go), so
// a project scaffolded by an older weld must gain such a file before di.go is
// regenerated to reference it, and adding a module to such a project regenerates
// di.go the same way. The rule is narrow on purpose: only a capability that
// declares the DI graph is considered, only the files it ships under that
// graph's own directory and only its Go files, so an arbitrary project-deleted
// file (a README, a config patch target, another capability's provider) is never
// resurrected. A file that already exists is never planned, so a project's edits
// to a stable seam survive.
func (p *planner) restoreMissingDIFiles() error {
	names, err := p.req.Catalog.Names()
	if err != nil {
		return err
	}
	for _, name := range names {
		if !p.present[name] {
			continue
		}
		capability, err := p.req.Catalog.Get(name)
		if err != nil {
			return err
		}
		if capability.DI == nil {
			continue
		}
		for _, file := range capability.Files {
			if path.Dir(file.Path) != capability.DI.Dir || !strings.HasSuffix(file.Path, ".go") {
				continue
			}
			if !entryApplies(p.present, file.When, file.WhenAbsent) {
				continue
			}
			if _, planned := p.planned[file.Path]; planned {
				continue
			}
			if _, err := os.Stat(filepath.Join(p.req.Dir, file.Path)); !errors.Is(err, os.ErrNotExist) {
				continue
			}
			content, err := capability.ReadFile(file)
			if err != nil {
				return err
			}
			vars := template.Vars{Name: p.manifest.Name, Module: p.manifest.Module, Version: capability.Version}
			role := file.Role
			if role == "" {
				role = project.RolePayload
			}
			if err := p.planNewFile(file.Path, capability.Name, "", role, template.Render(content, vars)); err != nil {
				return err
			}
		}
	}
	return nil
}

// diModules turns the manifest's business modules into the graph contribution a
// capability's DI template renders. Modules are recorded separately from
// capabilities (they carry their own name), so the graph follows them without a
// runtime registry, and the order is the install order so a regenerated graph is
// deterministic.
func diModules(manifest *project.Manifest) []template.DIModule {
	if len(manifest.Modules) == 0 {
		return nil
	}
	modules := make([]template.DIModule, 0, len(manifest.Modules))
	for _, module := range manifest.Modules {
		modules = append(modules, template.DIModule{Name: module.Name, Title: template.ExportName(module.Name)})
	}
	return modules
}

// diReservedImportNames are the import names the generated graph already uses,
// so a page alias never shadows one of them.
var diReservedImportNames = map[string]bool{
	"context": true, "errors": true, "nethttp": true, "os": true, "strings": true,
	"loom": true, "config": true, "cron": true, "httpserver": true, "httpx": true,
	"web": true, "logging": true, "pgxpool": true, "data": true, "migrate": true,
	"seeder": true, "inertiaapp": true, "di": true,
}

// diPages turns the manifest's page groups into the graph contribution a
// capability's DI template renders, with an import alias that cannot collide
// with a business module package of the same name (internal/modules/articles and
// internal/pages/articles may coexist; the page is imported as articlespage).
func diPages(manifest *project.Manifest, modules []template.DIModule) []template.DIPage {
	if len(manifest.Pages) == 0 {
		return nil
	}
	used := make(map[string]bool, len(modules)+len(diReservedImportNames))
	for name := range diReservedImportNames {
		used[name] = true
	}
	for _, module := range modules {
		used[module.Name] = true
	}
	pages := make([]template.DIPage, 0, len(manifest.Pages))
	for _, page := range manifest.Pages {
		base := page.Name + "page"
		alias := base
		for suffix := 2; used[alias]; suffix++ {
			alias = base + strconv.Itoa(suffix)
		}
		used[alias] = true
		pages = append(pages, template.DIPage{Name: page.Name, Title: template.ExportName(page.Name), Alias: alias})
	}
	return pages
}

// reconcileDI renders the dependency graph of every installed capability that
// declares one, against the installed capability set.
//
// It runs whenever a plan is built, so adding a capability that feeds the graph
// (for example db) regenerates the graph deterministically instead of appending
// an order-dependent fragment. When the rendered source is unchanged it plans
// nothing, so a repeat add is a no-op.
func reconcileDI(req Request, manifest *project.Manifest, present map[string]bool, planned map[string][]byte, upsert func(project.Operation), result *Result) error {
	names, err := req.Catalog.Names()
	if err != nil {
		return err
	}
	for _, name := range names {
		if !present[name] {
			continue
		}
		capability, err := req.Catalog.Get(name)
		if err != nil {
			return err
		}
		if capability.DI == nil {
			continue
		}
		vars := template.DITemplateVars{
			Name:    manifest.Name,
			Module:  manifest.Module,
			Version: capability.Version,
			Caps:    template.CapabilitySet(present),
			Modules: diModules(manifest),
			Pages:   diPages(manifest, diModules(manifest)),
		}
		graph, err := capability.RenderDIGraph(vars)
		if err != nil {
			return err
		}
		test, err := capability.RenderDITest(vars)
		if err != nil {
			return err
		}
		sources := []struct {
			path    string
			content []byte
		}{
			{path.Join(capability.DI.Dir, "di.go"), graph},
			{path.Join(capability.DI.Dir, "di_test.go"), test},
		}
		for _, source := range sources {
			if source.content == nil {
				continue
			}
			current, managed, err := currentContent(req.Dir, source.path, planned, manifest)
			if err != nil {
				return err
			}
			if !managed {
				return &project.ConflictError{Path: source.path, Reason: "unmanaged file already exists"}
			}
			if bytes.Equal(current, source.content) {
				continue
			}
			// A generated source is not an editable seam, but silently replacing a
			// hand-written dependency can compile while dropping business behavior.
			// Check the original baseline before recording the newly rendered one.
			if _, alreadyPlanned := planned[source.path]; !alreadyPlanned && current != nil {
				for _, entry := range manifest.Files {
					if entry.Path == source.path && (manifest.LegacyBaseline || !entry.Baseline || project.HashContent(current) != entry.SHA256) {
						return &project.ConflictError{Path: source.path, Reason: "generated DI source was modified or has no trustworthy baseline; move business wiring to stable provider seams, create modules with weld add module <name>, then restore the generated source before retrying; for a legacy source without a trustworthy baseline, review and preserve its wiring before removing only that source to regenerate it\n" + project.UnifiedDiff(source.path, current, source.content)}
					}
				}
			}
			planned[source.path] = source.content
			upsert(project.Operation{Path: source.path, Content: source.content, Overwrite: current != nil, Expected: project.Expect(current, current != nil)})
			manifest.SetFile(source.path, capability.Name, project.RoleGenerated, source.content)
			result.GenerateLoom = true
			result.DIPackage = capability.DI.Dir
		}
	}
	return nil
}

// currentContent returns the content path will have once this plan is applied.
// managed reports whether weld may write it: a file already planned, a file that
// does not exist, or a file the manifest records as weld-owned.
func currentContent(root, path string, planned map[string][]byte, manifest *project.Manifest) (content []byte, managed bool, err error) {
	if content, ok := planned[path]; ok {
		return content, true, nil
	}
	raw, readErr := os.ReadFile(filepath.Join(root, path))
	switch {
	case readErr == nil:
		return raw, manifest.Owns(path), nil
	case errors.Is(readErr, os.ErrNotExist):
		return nil, true, nil
	default:
		return nil, false, readErr
	}
}
