package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Xwudao/weld/internal/httpcontract"
)

func newRoutesGenerateCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "generate", Short: "generate TypeScript URL helpers for named Inertia page routes", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		dir, _ := cmd.Flags().GetString("dir")
		dry, _ := cmd.Flags().GetBool("dry-run")
		check, _ := cmd.Flags().GetBool("check")
		changed, err := httpcontract.RefreshRoutes(dir, dry || check)
		if err != nil {
			return err
		}
		switch {
		case !changed:
			fmt.Fprintln(cmd.OutOrStdout(), "web/src/routes.ts is current")
		case check:
			return fmt.Errorf("web/src/routes.ts is stale; run weld routes generate")
		case dry:
			fmt.Fprintln(cmd.OutOrStdout(), "dry run: generate web/src/routes.ts")
		default:
			fmt.Fprintln(cmd.OutOrStdout(), "generated web/src/routes.ts")
		}
		return nil
	}}
	cmd.Flags().Bool("check", false, "fail if the generated file is missing or stale without writing it")
	return cmd
}
