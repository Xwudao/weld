package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Xwudao/weld/internal/scaffold"
	"github.com/Xwudao/weld/internal/template"
)

// newAddModuleCommand builds `weld add module <name>`.
func newAddModuleCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "module <name>",
		Short: "add an HTTP business module under internal/modules/<name>",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 {
				return fmt.Errorf("usage: %s add module <name> [--command] [--adopt] [--dir dir] [--dry-run]", progName)
			}
			return nil
		},
		RunE: runAddModule,
	}
	cmd.Flags().Bool("command", false, "also add a root command group backed by the module's Service")
	cmd.Flags().Bool("adopt", false, "register an existing hand-written internal/modules/<name> package instead of generating one")
	cmd.Flags().Bool("with-dependencies", false, "install missing required capabilities instead of failing")
	return cmd
}

// runAddModule plans and applies `weld add module <name>` with an optional
// `--command` root command group.
func runAddModule(cmd *cobra.Command, args []string) error {
	stdout := cmd.OutOrStdout()
	dir, err := cmd.Flags().GetString("dir")
	if err != nil {
		return err
	}
	dryRun, err := cmd.Flags().GetBool("dry-run")
	if err != nil {
		return err
	}
	withCommand, err := cmd.Flags().GetBool("command")
	if err != nil {
		return err
	}
	withDependencies, err := cmd.Flags().GetBool("with-dependencies")
	if err != nil {
		return err
	}
	adopt, err := cmd.Flags().GetBool("adopt")
	if err != nil {
		return err
	}

	result, err := scaffold.AddModule(scaffold.Request{Dir: dir, Catalog: template.Load(), Command: withCommand, WithDependencies: withDependencies, Adopt: adopt}, args[0])
	if err != nil {
		return err
	}
	return applyAddResult(stdout, result, dryRun)
}
