package cli

import (
	"fmt"
	"io"

	"github.com/Xwudao/weld/internal/scaffold"
)

func printResult(stdout io.Writer, result *scaffold.Result, dryRun bool) {
	printNotes(stdout, result)
	printOperations(stdout, result, dryRun)
}

// printNotes prints the plan's human-readable observations.
func printNotes(stdout io.Writer, result *scaffold.Result) {
	for _, note := range result.Notes {
		fmt.Fprintln(stdout, note)
	}
}

// printOperations prints the planned file operations. An empty plan says "No
// changes." unless a note already explained the state.
func printOperations(stdout io.Writer, result *scaffold.Result, dryRun bool) {
	if len(result.Operations) == 0 {
		if len(result.Notes) == 0 {
			fmt.Fprintln(stdout, "No changes.")
		}
		return
	}
	if dryRun {
		fmt.Fprintf(stdout, "Plan (%d change(s), dry run):\n", len(result.Operations))
	} else {
		fmt.Fprintf(stdout, "Applied %d change(s):\n", len(result.Operations))
	}
	for _, operation := range result.Operations {
		action := "add"
		switch {
		case operation.Delete:
			action = "remove"
		case operation.Overwrite:
			action = "update"
		}
		fmt.Fprintf(stdout, "  %s %s\n", action, operation.Path)
	}
}
