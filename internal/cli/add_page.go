package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Xwudao/weld/internal/scaffold"
	"github.com/Xwudao/weld/internal/template"
)

// newAddPageCommand builds `weld add page <name>`.
func newAddPageCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "page <name>",
		Short: "add an Inertia page group under internal/pages/<name> and web/src/pages/<Title>",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 {
				return fmt.Errorf("usage: %s add page <name> [--crud | --adopt] [--with-dependencies] [--dir dir] [--dry-run]", progName)
			}
			return nil
		},
		RunE: runAddPage,
	}
	cmd.Flags().Bool("crud", false, "scaffold list, create, show, edit and mutation routes with an in-memory example")
	cmd.Flags().Bool("adopt", false, "register an existing hand-written internal/pages/<name> package instead of generating one")
	cmd.Flags().Bool("with-dependencies", false, "install the missing inertia capability (and its requirements) instead of failing")
	return cmd
}

// runAddPage plans and applies `weld add page <name>`.
func runAddPage(cmd *cobra.Command, args []string) error {
	stdout := cmd.OutOrStdout()
	dir, err := cmd.Flags().GetString("dir")
	if err != nil {
		return err
	}
	dryRun, err := cmd.Flags().GetBool("dry-run")
	if err != nil {
		return err
	}
	adopt, err := cmd.Flags().GetBool("adopt")
	if err != nil {
		return err
	}
	withDependencies, err := cmd.Flags().GetBool("with-dependencies")
	if err != nil {
		return err
	}

	crud, _ := cmd.Flags().GetBool("crud")
	result, err := scaffold.AddPage(scaffold.Request{Dir: dir, Catalog: template.Load(), WithDependencies: withDependencies, Adopt: adopt, PageCRUD: crud}, args[0])
	if err != nil {
		return err
	}
	return applyAddResult(stdout, result, dryRun)
}
