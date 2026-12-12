package cli

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/Xwudao/weld/internal/project"
)

// Wrap RunE rather than using PostRun: Cobra skips post-run hooks on error.
// The lock spans planning through verification, including any rollback.
func guardWrites(cmd *cobra.Command) {
	for _, child := range cmd.Commands() {
		guardWrites(child)
	}
	run := cmd.RunE
	if run == nil {
		return
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) (err error) {
		dry, _ := cmd.Flags().GetBool("dry-run")
		check, _ := cmd.Flags().GetBool("check")
		if dry || check {
			return run(cmd, args)
		}
		dir, err := cmd.Flags().GetString("dir")
		if err != nil {
			return err
		}
		unlock, err := project.Lock(dir)
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, unlock()) }()
		return run(cmd, args)
	}
}
