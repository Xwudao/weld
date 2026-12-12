package cli

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/Xwudao/weld/internal/db"
	"github.com/Xwudao/weld/internal/project"
)

// newGenSQLCCommand builds `weld gen sqlc`.
func newGenSQLCCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "sqlc",
		Short: "regenerate internal/data/sqlc from db/migrations and db/query",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 0 {
				return fmt.Errorf("usage: %s gen sqlc [--check] [--dir dir] [--dry-run]", progName)
			}
			return nil
		},
		RunE: runGenSQLC,
	}
	cmd.Flags().Bool("check", false, "report stale generated files and fail instead of writing")
	return cmd
}

// runGenSQLC plans and applies `weld gen sqlc`.
func runGenSQLC(cmd *cobra.Command, args []string) error {
	dir, err := cmd.Flags().GetString("dir")
	if err != nil {
		return err
	}
	dryRun, err := cmd.Flags().GetBool("dry-run")
	if err != nil {
		return err
	}
	check, err := cmd.Flags().GetBool("check")
	if err != nil {
		return err
	}
	return genSQLC(cmd.OutOrStdout(), cmd.ErrOrStderr(), dir, check, dryRun)
}

// genSQLC regenerates internal/data/sqlc with the pinned generator. It is a
// no-op note when the db capability is not installed.
func genSQLC(stdout, stderr io.Writer, dir string, check, dryRun bool) error {
	manifest, err := project.Load(dir)
	if err != nil {
		return err
	}
	if !manifest.HasCapability("db") {
		fmt.Fprintln(stdout, "db is not installed; nothing to generate.")
		return nil
	}
	result, err := db.SQLC(db.SQLCRequest{
		Dir:    dir,
		Check:  check,
		DryRun: dryRun,
		Stdout: stdout,
		Stderr: stderr,
	})
	if err != nil {
		return err
	}
	if dryRun {
		label := "generator"
		if check {
			label = "check"
		}
		fmt.Fprintf(stdout, "Plan (1 %s, dry run):\n  %s\n", label, result.Step)
		return nil
	}
	if check {
		fmt.Fprintln(stdout, "generated sqlc files are up to date.")
		return nil
	}
	fmt.Fprintf(stdout, "Ran 1 generator (sqlc):\n  %s\n", result.Step)
	return nil
}
