package doctor

import (
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Xwudao/weld/internal/project"
	"github.com/Xwudao/weld/internal/template"
)

// ownedPackages returns the directories the installed capabilities declare they
// own outright, keyed to the capability that declared each one.
//
// Ownership is declared, not guessed: internal/data or internal/config hold
// payload files too, but a project is meant to add repository or section files
// there, while every file in internal/httpx is a toolkit payload an upgrade may
// rewrite.
func ownedPackages(manifest *project.Manifest, catalog *template.Catalog) map[string]string {
	owned := map[string]string{}
	if catalog == nil {
		catalog = template.Load()
	}
	refs := append([]project.CapabilityRef{manifest.Base}, manifest.Capabilities...)
	for _, ref := range refs {
		capability, err := catalog.Get(ref.Name)
		if err != nil {
			continue
		}
		for _, dir := range capability.OwnsPackages {
			owned[dir] = capability.Name
		}
	}
	return owned
}

// checkUnmanagedPackageFiles warns about a Go file a project added to a package
// weld owns outright.
//
// This is the drift a manifest cannot see: a capability that declares
// internal/httpx owns it, so `weld upgrade` may rewrite every file there, and a
// hand-written client_ip.go beside them either duplicates a shipped middleware
// or breaks when the toolkit changes. A warning, not a failure: the file may be
// legitimate, but the project should move it to a package that owns its behavior
// (internal/middleware for an HTTP middleware) or record it.
func checkUnmanagedPackageFiles(dir string, manifest *project.Manifest, catalog *template.Catalog, add func(string, Level, string, ...any)) {
	owned := ownedPackages(manifest, catalog)
	if len(owned) == 0 {
		add("package ownership", LevelOK, "no installed capability declares a package it owns outright")
		return
	}
	managed := map[string]bool{}
	for _, file := range manifest.Files {
		managed[file.Path] = true
	}

	names := make([]string, 0, len(owned))
	for name := range owned {
		names = append(names, name)
	}
	sort.Strings(names)

	var findings []string
	for _, name := range names {
		entries, err := os.ReadDir(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			continue
		}
		var extra []string
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
				continue
			}
			if managed[path.Join(name, entry.Name())] {
				continue
			}
			extra = append(extra, path.Join(name, entry.Name()))
		}
		if len(extra) == 0 {
			continue
		}
		findings = append(findings, strings.Join(extra, ", "))
	}
	if len(findings) == 0 {
		add("package ownership", LevelOK, "no hand-written file in %d weld-owned package(s)", len(owned))
		return
	}
	add("package ownership", LevelWarn,
		"hand-written file(s) in a package weld owns outright: %s; move each to a package that owns its behavior (internal/middleware for an HTTP middleware), because an upgrade may rewrite the payloads beside it",
		strings.Join(findings, "; "))
}
