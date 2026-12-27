package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Xwudao/weld/internal/scaffold"
	"github.com/Xwudao/weld/internal/template"
)

// newAddCommand builds `weld add`, whose `module` and `command` subcommands are
// separate from the additive capability set.
func newAddCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "add <capability> [capability...]",
		Short: "additively extend an existing project in place",
		Long:  addHelp(),
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) < 1 {
				return fmt.Errorf("usage: %s add <capability> [capability...] [--with-dependencies] [--dir dir] [--dry-run]\n       %s add seeder <name> [--with-dependencies] [--dir dir] [--dry-run]\n       %s add middleware <name> [--with-dependencies] [--dir dir] [--dry-run]\n       %s add listener <name> [--with-dependencies] [--dir dir] [--dry-run]\n       %s add job <name> [--schedule spec] [--with-dependencies] [--dir dir] [--dry-run]\n       %s add module <name> [--command] [--adopt] [--with-dependencies] [--dir dir] [--dry-run]\n       %s add page <name> [--crud | --adopt] [--with-dependencies] [--dir dir] [--dry-run]\n       %s add command <name> [--with-dependencies] [--dir dir] [--dry-run]\n       %s add enum <name> <value> [value...] [--dir dir] [--dry-run]", progName, progName, progName, progName, progName, progName, progName, progName, progName)
			}
			return nil
		},
		RunE: runAdd,
	}
	cmd.Flags().Bool("with-dependencies", false, "install missing required capabilities instead of failing")
	cmd.AddCommand(newAddModuleCommand(), newAddPageCommand(), newAddCrudSubcommand(), newAddCommandSubcommand(), newAddSeederSubcommand(), newAddMiddlewareSubcommand(), newAddListenerSubcommand(), newAddJobSubcommand(), newAddEnumCommand())
	return cmd
}

// addHelp lists the embedded catalog rather than maintaining a second manual
// capability list that could go stale when a template capability is added.
func addHelp() string {
	var b strings.Builder
	b.WriteString("Add one or more capabilities to an existing project.\n\nAvailable capabilities:\n")
	catalog := template.Load()
	names, err := catalog.Names()
	if err != nil {
		return b.String() + "  (catalog unavailable)\n"
	}
	for _, name := range names {
		capability, err := catalog.Get(name)
		if err != nil || capability.Kind != template.KindAdd {
			continue
		}
		fmt.Fprintf(&b, "  %-9s %s\n", name, capability.Summary)
	}
	b.WriteString("\nSeveral capabilities can be added in one command (`weld add loom http redis`);")
	b.WriteString("\nthey share one plan, so a requirement they have in common is installed once,")
	b.WriteString("\nand naming more than one implies --with-dependencies.")
	b.WriteString("\n\nA single capability's required capabilities are not installed automatically: a")
	b.WriteString("\nmissing requirement is an error unless --with-dependencies is given.")
	b.WriteString("\n\n`weld add crud <name> [field:type...]` writes a database-backed resource: a")
	b.WriteString("\nmigration, sqlc queries, a repository and a list/get/create/update/delete")
	b.WriteString("\nmodule, then runs sqlc, Loom and go build, rolling back if any step fails.")
	b.WriteString("\n\n`weld add page <name>` writes an Inertia page group: internal/pages/<name>")
	b.WriteString("\n(a Page type, NewPage and Register(*httpx.Router)) and the default React")
	b.WriteString("\ncomponent web/src/pages/<Title>/Index.tsx for GET /<name>. It requires the")
	b.WriteString("\ninertia capability; --crud scaffolds resource routes and forms. --adopt")
	b.WriteString("\nregisters an existing package without writing files.")
	b.WriteString("\n\n`weld add seeder <name>` writes internal/data/seeder/seed_<name>.go and")
	b.WriteString("\nregisters it in the seed capability's register.go index.")
	b.WriteString("\n\n`weld add middleware <name>` writes internal/middleware/<name>.go and its test;")
	b.WriteString("\nwire it yourself in internal/httpserver/middleware.go (requires http).")
	b.WriteString("\n\n`weld add listener <name>` writes internal/listeners/<name>.go (an event type and")
	b.WriteString("\nits Handle<Event> listener) and its test; register it yourself in")
	b.WriteString("\ninternal/di/events_listeners.go (requires events).")
	b.WriteString("\n\n`weld add job <name> [--schedule spec]` writes internal/jobs/<name>.go (the job,")
	b.WriteString("\nits registry name and schedule) and its test; register it yourself in")
	b.WriteString("\ninternal/di/cron_jobs.go (requires cron).")
	b.WriteString("\n\n`weld add enum <name> <value>...` writes internal/enums/<name>.go (the type and")
	b.WriteString("\nits string constants, written once) and generates internal/enums/<name>_gen.go")
	b.WriteString("\n(the derived methods). <name> is lower_snake_case and the exported type is its")
	b.WriteString("\nCamelCase form (config_key -> ConfigKey). Run `weld gen enum` to refresh the")
	b.WriteString("\ngenerated file after editing the constants.")
	b.WriteString("\n\nRun `weld list` to see installed capabilities in this project.")
	return b.String()
}

// runAdd plans and applies `weld add <capability>`.
func runAdd(cmd *cobra.Command, args []string) error {
	stdout := cmd.OutOrStdout()
	dir, err := cmd.Flags().GetString("dir")
	if err != nil {
		return err
	}
	dryRun, err := cmd.Flags().GetBool("dry-run")
	if err != nil {
		return err
	}
	withDependencies, err := cmd.Flags().GetBool("with-dependencies")
	if err != nil {
		return err
	}
	// Naming several capabilities is already an explicit request for the set, so
	// their shared requirement chain is installed without repeating the opt-in.
	if len(args) > 1 {
		withDependencies = true
	}

	result, err := scaffold.Add(scaffold.Request{Dir: dir, Catalog: template.Load(), WithDependencies: withDependencies}, args...)
	if err != nil {
		return err
	}
	return applyAddResult(stdout, result, dryRun)
}

// applyAddResult prints an add plan and, unless it is a dry run, applies it.
func applyAddResult(stdout io.Writer, result *scaffold.Result, dryRun bool) error {
	if dryRun {
		printResult(stdout, result, true)
		return nil
	}
	if err := result.Apply(); err != nil {
		return err
	}
	printResult(stdout, result, false)
	if len(result.Operations) > 0 {
		fmt.Fprintf(stdout, "\nNext:\n  make build\n")
	}
	return nil
}
