package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Xwudao/weld/internal/project"
	"github.com/Xwudao/weld/internal/semver"
	"github.com/Xwudao/weld/internal/template"
)

// newListCommand builds `weld list` (alias `ls`).
func newListCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "show available capabilities and, inside a project, what is installed",
		RunE:    runList,
	}
}

// runList prints the capability catalog and, inside a project, what is
// installed.
func runList(cmd *cobra.Command, args []string) error {
	stdout := cmd.OutOrStdout()
	dir, err := cmd.Flags().GetString("dir")
	if err != nil {
		return err
	}
	catalog := template.Load()
	names, err := catalog.Names()
	if err != nil {
		return err
	}
	manifest, loadErr := project.Load(dir)

	fmt.Fprintln(stdout, "Available capabilities:")
	for _, name := range names {
		capability, err := catalog.Get(name)
		if err != nil {
			return err
		}
		mark := " "
		if loadErr == nil && manifest.HasCapability(name) {
			mark = "*"
		}
		fmt.Fprintf(stdout, "  %s %-6s v%-7s %-6s %s\n", mark, capability.Name, capability.Version, capability.Kind, capability.Summary)
	}
	if loadErr != nil {
		fmt.Fprintf(stdout, "\nNo weld project in %s (run: %s new <name>)\n", dir, progName)
		return nil
	}
	fmt.Fprintf(stdout, "\nInstalled in %s:\n", manifest.Name)
	behind := false
	baseHint := upgradeHint(catalog, manifest.Base.Name, manifest.Base.Version)
	if baseHint != "" {
		behind = true
	}
	fmt.Fprintf(stdout, "  * base   v%s%s\n", manifest.Base.Version, baseHint)
	for _, capability := range manifest.Capabilities {
		hint := upgradeHint(catalog, capability.Name, capability.Version)
		if hint != "" {
			behind = true
		}
		fmt.Fprintf(stdout, "  * %-6s v%s%s (applied %s)\n", capability.Name, capability.Version, hint, capability.AppliedAt)
	}
	if len(manifest.Modules) > 0 {
		fmt.Fprintf(stdout, "\nModules in %s:\n", manifest.Name)
		for _, module := range manifest.Modules {
			fmt.Fprintf(stdout, "  * %-8s v%s (applied %s)\n", module.Name, module.Version, module.AppliedAt)
		}
	}
	if len(manifest.Pages) > 0 {
		fmt.Fprintf(stdout, "\nPages in %s:\n", manifest.Name)
		for _, page := range manifest.Pages {
			fmt.Fprintf(stdout, "  * %-8s v%s (applied %s)\n", page.Name, page.Version, page.AppliedAt)
		}
	}
	if len(manifest.Commands) > 0 {
		fmt.Fprintf(stdout, "\nCommands in %s:\n", manifest.Name)
		for _, command := range manifest.Commands {
			kind := "independent"
			if manifest.HasModule(command.Name) {
				kind = "module-backed"
			}
			fmt.Fprintf(stdout, "  * %-8s v%s (%s, applied %s)\n", command.Name, command.Version, kind, command.AppliedAt)
		}
	}
	if drift := manifest.Drift(dir); len(drift) > 0 {
		fmt.Fprintf(stdout, "\n%d managed file(s) changed since install:\n", len(drift))
		for _, item := range drift {
			fmt.Fprintf(stdout, "  %s (%s)\n", item.Path, item.Reason)
		}
	}
	if behind {
		fmt.Fprintf(stdout, "\nThis weld ships a newer payload for an installed capability (run: %s upgrade)\n", progName)
	}
	return nil
}

// upgradeHint renders the "(vX available)" suffix for an installed capability
// this weld build ships a newer version of. It is silent for a capability this
// weld does not ship, or one whose recorded version cannot be compared.
func upgradeHint(catalog *template.Catalog, name, installed string) string {
	capability, err := catalog.Get(name)
	if err != nil {
		return ""
	}
	newer, err := semver.IsNewer(capability.Version, installed)
	if err != nil || !newer {
		return ""
	}
	return fmt.Sprintf(" (v%s available)", capability.Version)
}
