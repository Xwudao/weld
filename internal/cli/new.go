package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Xwudao/weld/internal/scaffold"
	"github.com/Xwudao/weld/internal/template"
)

// newNewCommand builds `weld new`.
func newNewCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "new <name>",
		Short: "create a minimal Go CLI project",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 {
				return fmt.Errorf("usage: %s new <name> [--module path] [--with capability,...] [--dir dir] [--dry-run]", progName)
			}
			return nil
		},
		RunE: runNew,
	}
	cmd.Flags().String("module", "", "Go module path (default example.com/<name>)")
	cmd.Flags().StringSlice("with", nil, "also install these capabilities and their requirements (comma-separated or repeated)")
	return cmd
}

// runNew plans and applies `weld new`.
func runNew(cmd *cobra.Command, args []string) error {
	stdout := cmd.OutOrStdout()
	module, err := cmd.Flags().GetString("module")
	if err != nil {
		return err
	}
	dir, err := cmd.Flags().GetString("dir")
	if err != nil {
		return err
	}
	dryRun, err := cmd.Flags().GetBool("dry-run")
	if err != nil {
		return err
	}

	with, err := cmd.Flags().GetStringSlice("with")
	if err != nil {
		return err
	}

	result, err := scaffold.CreateWith(scaffold.Request{
		Dir:     dir,
		Name:    args[0],
		Module:  module,
		Version: version,
		Catalog: template.Load(),
	}, with...)
	if err != nil {
		return err
	}
	if dryRun {
		printResult(stdout, result, true)
		return nil
	}
	if err := result.Apply(); err != nil {
		return err
	}
	printResult(stdout, result, false)
	next := "go run . help"
	if len(with) > 0 {
		next = "make build"
	}
	fmt.Fprintf(stdout, "\nNext:\n  cd %s\n  %s\n", result.Dir, next)
	return nil
}
