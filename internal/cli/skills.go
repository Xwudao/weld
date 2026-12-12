package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Xwudao/weld/internal/project"
	"github.com/Xwudao/weld/internal/skills"
	"github.com/Xwudao/weld/internal/template"
)

// newSkillsCommand builds `weld skills`.
func newSkillsCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "skills",
		Short: "generate the project's agent skill file",
		RunE:  runSkills,
	}
}

// runSkills generates or refreshes the project's agent skill file.
func runSkills(cmd *cobra.Command, args []string) error {
	stdout := cmd.OutOrStdout()
	dir, err := cmd.Flags().GetString("dir")
	if err != nil {
		return err
	}
	dryRun, err := cmd.Flags().GetBool("dry-run")
	if err != nil {
		return err
	}

	manifest, err := project.Load(dir)
	if err != nil {
		return err
	}
	result, err := skills.Generate(dir, manifest, template.Load())
	if err != nil {
		return err
	}
	if result.Changed {
		action := "add"
		if result.Existing {
			action = "update"
		}
		if dryRun {
			fmt.Fprintf(stdout, "Plan (1 change(s), dry run):\n  %s %s\n", action, result.Path)
			return nil
		}
		if err := result.Apply(dir); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Applied 1 change(s):\n  %s %s\n", action, result.Path)
		return nil
	}
	fmt.Fprintf(stdout, "%s is up to date.\n", result.Path)
	return nil
}
