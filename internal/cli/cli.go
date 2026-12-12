// Package cli implements the weld command line.
//
// The command tree is built with Cobra so the dispatch, help and flag handling
// match the generated applications' command trees. Run keeps the tool's public
// shape: it takes the argument vector and the output writers, returns a non-nil
// error on failure, and never prints an error itself, so the caller reports it
// exactly once.
package cli

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	weldtemplate "github.com/Xwudao/weld/internal/weldtemplate"
)

const (
	progName = "weld"
	version  = "0.8.0"
)

// Run executes a weld invocation and returns a non-nil error on failure. It
// neither prints the error nor exits: main reports a returned error once and
// sets the exit status, so the command tree stays silent here.
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	root := newRootCommand()
	root.SetArgs(args)
	root.SetIn(stdin)
	root.SetOut(stdout)
	root.SetErr(stderr)
	return root.Execute()
}

// newRootCommand builds the root command with every weld command attached.
func newRootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:   progName,
		Short: "progressive Go scaffold",
		Long:  usageLong,
		// main reports a failed command once, through its own error writer, so
		// the command tree stays silent here: no "Error:" line and no usage
		// dump on a bad flag or a missing argument.
		SilenceErrors: true,
		SilenceUsage:  true,
		// A bare invocation (no subcommand) shows help. Anything else that is
		// not a known command is an unknown-command error, matching the tool's
		// earlier dispatcher.
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return nil
			}
			return fmt.Errorf("unknown command %q (run: %s help)", args[0], progName)
		},
		RunE: func(cmd *cobra.Command, args []string) error { return cmd.Help() },
	}
	root.Version = fmt.Sprintf("%s (templates %s)", version, weldtemplate.Version)
	root.SetVersionTemplate(progName + " {{.Version}}\n")
	// weld ships no shell-completion generator; keep the command surface to the
	// commands the tool actually contributes.
	root.CompletionOptions.DisableDefaultCmd = true
	// --dir and --dry-run are shared by every project-aware command, so they
	// are persistent flags defined once here.
	root.PersistentFlags().String("dir", ".", "project directory")
	root.PersistentFlags().Bool("dry-run", false, "print the plan without writing")
	root.PersistentFlags().Bool("no-hooks", false, "skip the weld.yml hooks for this run")
	root.AddCommand(
		newNewCommand(),
		newAddCommand(),
		newRemoveCommand(),
		newUpgradeCommand(),
		newGenCommand(),
		newListCommand(),
		newExplainCommand(),
		newSkillsCommand(),
		newBuildCommand(),
		newDockerCommand(),
		newDevCommand(),
		newSeedCommand(),
		newTestCommand(),
		newDeployCommand(),
		newReleaseCommand(),
		newDBCommand(),
		newDoctorCommand(),
		newConfigCommand(),
		newHTTPCommand(),
		newClientCommand(),
		newRoutesCommand(),
		newVersionCommand(),
	)
	for _, cmd := range root.Commands() {
		switch cmd.Name() {
		case "add", "remove", "upgrade", "gen", "skills", "client":
			guardWrites(cmd)
		case "db", "config", "http":
			for _, child := range cmd.Commands() {
				switch child.Name() {
				case "create", "init", "export":
					guardWrites(child)
				}
			}
		}
	}
	return root
}

// newVersionCommand builds the version command. The root's --version/-v flag
// prints the same line, so `weld version`, `weld --version` and `weld -v`
// agree.
func newVersionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "print the version",
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Fprintf(cmd.OutOrStdout(), "%s %s (templates %s)\n", progName, version, weldtemplate.Version)
			return nil
		},
	}
}
