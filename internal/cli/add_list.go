package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Xwudao/weld/internal/template"
)

func newAddListCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "list all addable capability names, one per line",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			capabilities, err := addCapabilities()
			if err != nil {
				return err
			}
			for _, capability := range capabilities {
				if _, err := fmt.Fprintln(cmd.OutOrStdout(), capability.Name); err != nil {
					return err
				}
			}
			return nil
		},
	}
}

// Keep list and help in the same alphabetical order, independent of project state.
func addCapabilities() ([]*template.Capability, error) {
	catalog := template.Load()
	names, err := catalog.Names()
	if err != nil {
		return nil, err
	}
	var capabilities []*template.Capability
	for _, name := range names {
		capability, err := catalog.Get(name)
		if err != nil {
			return nil, err
		}
		if capability.Kind == template.KindAdd {
			capabilities = append(capabilities, capability)
		}
	}
	return capabilities, nil
}
