package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Xwudao/weld/internal/scaffold"
	"github.com/Xwudao/weld/internal/template"
)

// newGenEnumCommand builds `weld gen enum`.
func newGenEnumCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "enum",
		Short: "regenerate internal/enums/*_gen.go from the enum definitions",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 0 {
				return fmt.Errorf("usage: %s gen enum [--check] [--prune] [--dir dir] [--dry-run]", progName)
			}
			return nil
		},
		RunE: runGenEnum,
	}
	cmd.Flags().Bool("check", false, "report stale generated files and fail instead of writing")
	cmd.Flags().Bool("prune", false, "delete a generated file whose enum no longer exists")
	return cmd
}

// runGenEnum plans and applies `weld gen enum`.
func runGenEnum(cmd *cobra.Command, args []string) error {
	stdout := cmd.OutOrStdout()
	dir, err := cmd.Flags().GetString("dir")
	if err != nil {
		return err
	}
	dryRun, err := cmd.Flags().GetBool("dry-run")
	if err != nil {
		return err
	}
	prune, err := cmd.Flags().GetBool("prune")
	if err != nil {
		return err
	}
	check, err := cmd.Flags().GetBool("check")
	if err != nil {
		return err
	}
	return genEnums(stdout, dir, prune, check, dryRun)
}

// genEnums regenerates the enum methods. With check it writes nothing and
// returns an error naming every stale file; otherwise it applies the plan
// unless dryRun is set.
func genEnums(stdout io.Writer, dir string, prune, check, dryRun bool) error {
	if check {
		stale, err := scaffold.CheckEnums(scaffold.Request{Dir: dir})
		if err != nil {
			return err
		}
		if len(stale) > 0 {
			return fmt.Errorf("generated enum files are out of date:\n  %s\nrun: %s gen enum", strings.Join(stale, "\n  "), progName)
		}
		fmt.Fprintln(stdout, "generated enum files are up to date.")
		return nil
	}

	result, err := scaffold.GenEnums(scaffold.Request{Dir: dir, Catalog: template.Load()}, prune)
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
	return nil
}
