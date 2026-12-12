package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/Xwudao/weld/internal/loomgen"
	"github.com/Xwudao/weld/internal/project"
)

// newGenLoomCommand builds `weld gen loom`.
func newGenLoomCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "loom",
		Short: "rebuild internal/di/loom_gen.go with the pinned generator",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 0 {
				return fmt.Errorf("usage: %s gen loom [--dir dir] [--dry-run]", progName)
			}
			return nil
		},
		RunE: runGenLoom,
	}
}

// runGenLoom rebuilds the Loom initializer with the pinned generator.
func runGenLoom(cmd *cobra.Command, args []string) error {
	stdout := cmd.OutOrStdout()
	dir, err := cmd.Flags().GetString("dir")
	if err != nil {
		return err
	}
	dryRun, err := cmd.Flags().GetBool("dry-run")
	if err != nil {
		return err
	}
	return genLoom(stdout, dir, dryRun)
}

// genLoom regenerates internal/di/loom_gen.go with the pinned generator. It is
// a no-op note when Loom is not installed.
func genLoom(stdout io.Writer, dir string, dryRun bool) error {
	manifest, err := project.Load(dir)
	if err != nil {
		return err
	}
	if !manifest.HasCapability("loom") {
		fmt.Fprintln(stdout, "loom is not installed; nothing to generate.")
		return nil
	}
	if _, err := os.Stat(filepath.Join(dir, "tools", "loom")); err != nil {
		return fmt.Errorf("tools/loom is missing; reinstall with: %s add loom", progName)
	}
	if dryRun {
		fmt.Fprintln(stdout, "Plan (1 change(s), dry run):\n  update internal/di/loom_gen.go")
		return nil
	}
	if err := loomgen.Generate(dir, "internal/di"); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "Regenerated internal/di/loom_gen.go")
	return nil
}
