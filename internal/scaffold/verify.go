package scaffold

import (
	"os"
	"os/exec"
	"strings"
)

// diagnosticLines returns the non-empty, trimmed lines of a check's output, which
// is the unit a before/after comparison works on.
func diagnosticLines(output []byte) []string {
	var lines []string
	for _, line := range strings.Split(string(output), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	return lines
}

// newDiagnostics returns the lines of output that did not appear in before, in
// order. It is what turns "does the check pass?" into "did this plan break
// something?", so a project that was already failing is not held hostage by it.
func newDiagnostics(before []string, output []byte) []string {
	known := make(map[string]bool, len(before))
	for _, line := range before {
		known[line] = true
	}
	var introduced []string
	for _, line := range diagnosticLines(output) {
		if !known[line] {
			introduced = append(introduced, line)
		}
	}
	return introduced
}

// goCheck runs a go subcommand inside the project. It mirrors the generator's
// environment: the project's own nested tool modules and any workspace file must
// not change what the check resolves.
func goCheck(dir string, args []string) ([]byte, error) {
	if len(args) == 0 {
		return nil, nil
	}
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod")
	return cmd.CombinedOutput()
}
