// Package scaffold builds the plans behind `weld new` and `weld add`.
//
// Planning and applying are separate: a plan is fully built and conflict-checked
// against the project before anything is written, which is what makes dry-run
// and safe failure possible.
package scaffold

import (
	"time"

	"github.com/Xwudao/weld/internal/project"
	"github.com/Xwudao/weld/internal/template"
)

// The Go module files are owned by the toolchain, not by weld: `go mod tidy`,
// every build and `go get` rewrite them, and a project may add requirements
// outside the weld:deps region on purpose (the region is regenerated, so
// hand-written requirements have to live elsewhere). `weld upgrade` therefore
// never rewrites them — it only extends them through a marker patch at install
// time — and their recorded hash is refreshed after a generator may have touched
// them, so toolchain churn is never reported as drift.
const (
	goModPath = "go.mod"
	goSumPath = "go.sum"
)

// Request describes a scaffold action.
type Request struct {
	Dir     string
	Name    string
	Module  string
	Version string
	Catalog *template.Catalog
	// Command requests the optional Cobra command group for `weld add module
	// <name> --command`. It is ignored by `weld new` and `weld add <capability>`.
	Command bool
	// WithDependencies installs a request's missing requirements in the same plan.
	// Without it a missing requirement is an error, so `weld add` never installs a
	// capability the caller did not ask for silently.
	WithDependencies bool
	// Verify is the go command that checks the project after the plan is written,
	// as a subcommand and its arguments (for example {"vet", "./..."}). An empty
	// list writes the plan unchecked, which is the library default; the CLI sets
	// it, so `weld upgrade` cannot leave a project that does not compile.
	Verify []string
	// Adopt registers an existing internal/modules/<name> package with `weld add
	// module <name> --adopt` instead of generating one. It is ignored elsewhere.
	Adopt bool
	// PageCRUD requests a complete resource example instead of a single index.
	PageCRUD bool
	// History recovers the content weld once wrote for a file the manifest only
	// records by hash, which turns an upgrade advisory into a three-way view
	// (what weld changed, what the project changed, a merge of both). A nil
	// History leaves advisories with the two-way diff; the CLI sets GitHistory.
	History History
	// Now overrides the clock used to version a capability migration. A nil clock
	// uses time.Now; tests set it so a planned migration filename is predictable.
	Now func() time.Time
}

// Result is a planned scaffold action.
type Result struct {
	// Dir is the project directory operations are relative to.
	Dir        string
	Operations []project.Operation
	Capability *template.Capability
	// Installed lists the capabilities this plan applies, dependencies first.
	Installed []string
	// Notes carries human-readable observations such as "already installed".
	Notes []string
	// GenerateLoom requests a Loom regeneration after the plan is written,
	// because an installed capability changed the dependency graph.
	GenerateLoom bool
	// DIPackage is the package directory to regenerate, relative to Dir.
	DIPackage string
	// GenerateSQLC requests a run of the project's pinned sqlc generator after
	// the plan is written and before Loom, because the plan added statements
	// that hand-written code already calls (`weld add crud`).
	GenerateSQLC bool
	// SQLCOutputs lists the generated files the sqlc run is expected to create,
	// so a rollback removes them along with restoring the files it rewrote.
	SQLCOutputs []string
	// Verify is the post-apply check, copied from the request. When it is set,
	// Apply runs it before and after the write: a project that already fails the
	// check is written with a note (the check cannot attribute a failure to this
	// plan), and a project that fails it afterwards is rolled back.
	Verify []string
	// NewDir marks a plan that creates Dir itself (`weld new`). Apply refuses it
	// when Dir has appeared since planning, and removes Dir again when the plan
	// fails, because nothing in it predates the plan.
	NewDir bool
	// Destructive plans recheck their inventory before taking a snapshot and
	// prune empty source directories only after the file transaction succeeds.
	preflight func() error
	pruneDirs []string
}
