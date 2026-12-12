package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Xwudao/weld/internal/scaffold"
	"github.com/Xwudao/weld/internal/template"
)

// newAddEnumCommand builds `weld add enum <name> <value>...`, which writes a
// typed string enum under internal/enums and generates its methods.
func newAddEnumCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "enum <name> <value> [value...]",
		Short: "add a typed string enum under internal/enums",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) < 2 {
				return fmt.Errorf("usage: %s add enum <name> <value> [value...] [--dir dir] [--dry-run]", progName)
			}
			return nil
		},
		RunE: runAddEnum,
	}
	return cmd
}

// runAddEnum plans and applies `weld add enum <name> <value>...`.
func runAddEnum(cmd *cobra.Command, args []string) error {
	stdout := cmd.OutOrStdout()
	dir, err := cmd.Flags().GetString("dir")
	if err != nil {
		return err
	}
	dryRun, err := cmd.Flags().GetBool("dry-run")
	if err != nil {
		return err
	}
	result, err := scaffold.AddEnum(scaffold.Request{Dir: dir, Catalog: template.Load()}, args[0], args[1:])
	if err != nil {
		return err
	}
	return applyAddResult(stdout, result, dryRun)
}
