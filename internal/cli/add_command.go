package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Xwudao/weld/internal/scaffold"
	"github.com/Xwudao/weld/internal/template"
)

// newAddCommandSubcommand builds `weld add command <name>`, which installs an
// independent root command group with no HTTP, configuration or database
// requirement.
func newAddCommandSubcommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "command <name>",
		Short: "add an independent root command group under internal/commands/<name>",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 {
				return fmt.Errorf("usage: %s add command <name> [--with-dependencies] [--dir dir] [--dry-run]", progName)
			}
			return nil
		},
		RunE: runAddCommand,
	}
	cmd.Flags().Bool("with-dependencies", false, "install missing required capabilities instead of failing")
	return cmd
}

// runAddCommand plans and applies `weld add command <name>`.
func runAddCommand(cmd *cobra.Command, args []string) error {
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

	result, err := scaffold.AddCommand(scaffold.Request{Dir: dir, Catalog: template.Load(), WithDependencies: withDependencies}, args[0])
	if err != nil {
		return err
	}
	return applyAddResult(stdout, result, dryRun)
}
