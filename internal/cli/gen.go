package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/Xwudao/weld/internal/project"
)

// newGenCommand builds `weld gen`, the umbrella for the project's code
// generators. A bare invocation runs every generator that applies; the `enum`,
// `loom` and `sqlc` subcommands select one.
func newGenCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "gen",
		Short: "regenerate the project's generated code",
		Long:  genHelp(),
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 0 {
				return fmt.Errorf("usage: %s gen [enum|loom|sqlc] [--dir dir] [--dry-run]", progName)
			}
			return nil
		},
		RunE: runGen,
	}
	cmd.AddCommand(newGenEnumCommand(), newGenLoomCommand(), newGenSQLCCommand())
	return cmd
}

// genHelp explains the generator surface.
func genHelp() string {
	return `Regenerate the project's generated code.

A bare ` + progName + ` gen runs every generator that applies to the project:

  enum   regenerate internal/enums/*_gen.go from the enum types and constants,
         so editing a value and running ` + progName + ` gen enum refreshes the derived methods
  loom   rebuild internal/di/loom_gen.go with the generator pinned in tools/loom
         (the same generator make generate runs, without the make fallback)
  sqlc   regenerate internal/data/sqlc from db/migrations and db/query with the
         generator pinned in db/tools (the same generator make sqlc runs)

The enum generator reads the human-owned internal/enums/*.go files (the type and
its constants) and writes one <name>_gen.go per enum. It never rewrites the
definition file. ` + progName + ` gen enum --check reports stale files without writing,
for CI; --prune deletes a generated file whose enum no longer exists.

The sqlc generator only applies when the db capability is installed.
` + progName + ` gen sqlc --check compares the committed generated files with the
pinned generator and fails instead of writing when they are stale. With the
sqlcx capability installed, both run through sqlc-dynamic from tools/sqlcx,
which also writes (or checks) internal/data/sqlc/dynamic.`
}

// runGen runs every generator that applies to the project.
func runGen(cmd *cobra.Command, args []string) error {
	stdout := cmd.OutOrStdout()
	dir, err := cmd.Flags().GetString("dir")
	if err != nil {
		return err
	}
	dryRun, err := cmd.Flags().GetBool("dry-run")
	if err != nil {
		return err
	}

	ran := false
	if _, err := os.Stat(filepath.Join(dir, "internal", "enums")); err == nil {
		if err := genEnums(stdout, dir, false, false, dryRun); err != nil {
			return err
		}
		ran = true
	}

	manifest, err := project.Load(dir)
	if err != nil {
		return err
	}
	if manifest.HasCapability("loom") {
		if err := genLoom(stdout, dir, dryRun); err != nil {
			return err
		}
		ran = true
	}
	if manifest.HasCapability("db") {
		if err := genSQLC(stdout, cmd.ErrOrStderr(), dir, false, dryRun); err != nil {
			return err
		}
		ran = true
	}
	if !ran {
		fmt.Fprintln(stdout, "Nothing to generate in this project.")
	}
	return nil
}
