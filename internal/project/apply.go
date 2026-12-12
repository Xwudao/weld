package project

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Operation is a single planned file write or delete.
//
// Expected pins the state used to compute the final content. A nil condition
// retains the original create/overwrite policy for unguarded callers.
type Operation struct {
	Path      string
	Content   []byte
	Overwrite bool
	Expected  *Precondition
	// Delete removes Path instead of writing Content. A missing file is skipped,
	// and the previous content is captured so a rollback restores it.
	Delete bool
}

// Precondition describes an input, distinguishing absence from an empty file.
type Precondition struct {
	Exists bool
	SHA256 string
}

// Expect records the bytes actually read by the planner, not the manifest's
// historical baseline (a patch may legitimately preserve local changes).
func Expect(content []byte, exists bool) *Precondition {
	if !exists {
		return &Precondition{}
	}
	return &Precondition{Exists: true, SHA256: HashContent(content)}
}

func (op Operation) check(content []byte, err error) error {
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if want := op.Expected; want != nil && (want.Exists != (err == nil) || want.Exists && want.SHA256 != HashContent(content)) {
		return &ConflictError{Path: op.Path, Reason: "file changed after planning; retry the command"}
	}
	if err == nil && !op.Overwrite && !op.Delete {
		return &ConflictError{Path: op.Path, Reason: "already exists"}
	}
	return nil
}

// CheckOperations rejects stale plans before any generator or write runs.
func CheckOperations(root string, operations []Operation) error {
	for _, op := range operations {
		if err := op.check(os.ReadFile(filepath.Join(root, op.Path))); err != nil {
			return err
		}
	}
	return nil
}

// ConflictError reports a precondition that would lose or clobber user data.
type ConflictError struct {
	Path   string
	Reason string
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("%s: %s", e.Path, e.Reason)
}

// Apply writes every operation, attempting a best-effort rollback on the first
// failure. Each file's previous content is captured before it is overwritten,
// so an error restores what was there. The rollback is best effort: it can
// itself fail (for example on a full disk), in which case Apply returns the
// original error and the project may still be partially updated.
func Apply(root string, operations []Operation) (err error) {
	if err := CheckOperations(root, operations); err != nil {
		return err
	}
	type backup struct {
		existed bool
		content []byte
		mode    os.FileMode
	}
	backups := make(map[string]backup, len(operations))
	defer func() {
		if err == nil {
			return
		}
		for path, previous := range backups {
			absolute := filepath.Join(root, path)
			if previous.existed {
				_ = writeAtomicMode(absolute, previous.content, previous.mode)
				continue
			}
			_ = os.Remove(absolute)
		}
	}()

	for _, operation := range operations {
		absolute := filepath.Join(root, operation.Path)
		existing, readErr := os.ReadFile(absolute)
		if err := operation.check(existing, readErr); err != nil {
			return err
		}
		switch {
		case readErr == nil:
			if _, seen := backups[operation.Path]; !seen {
				info, err := os.Stat(absolute)
				if err != nil {
					return err
				}
				backups[operation.Path] = backup{existed: true, content: existing, mode: info.Mode().Perm()}
			}
		case errors.Is(readErr, os.ErrNotExist):
			if _, seen := backups[operation.Path]; !seen {
				backups[operation.Path] = backup{}
			}
		default:
			return readErr
		}

		if operation.Delete {
			if err := os.Remove(absolute); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(absolute), 0o755); err != nil {
			return err
		}
		if err := writeAtomic(absolute, operation.Content); err != nil {
			return err
		}
	}
	return nil
}

func writeAtomic(path string, content []byte) error {
	return writeAtomicMode(path, content, 0o644)
}

func writeAtomicMode(path string, content []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".weld-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(content); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Chmod(tmpName, mode); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

func markerToken(marker, suffix string) string { return "weld:" + marker + ":" + suffix }

// isMarkerLine reports whether line is a comment whose only content is the weld
// marker token. Markers use the host file's comment syntax, so both
// "# weld:<marker>:begin" (Makefile, .gitignore) and
// "// weld:<marker>:begin" (Go) are accepted.
func isMarkerLine(line, token string) bool {
	trimmed := strings.TrimLeft(strings.TrimSpace(line), "#/")
	return strings.TrimSpace(trimmed) == token
}

// markerBounds returns the line indices of the named begin/end marker pair. A
// pair whose begin line exists but has no end line reports found, not closed, so
// a caller can distinguish "no extension point" from "unterminated one".
func markerBounds(lines []string, marker string) (begin, end int, found, closed bool) {
	for i, line := range lines {
		if !isMarkerLine(line, markerToken(marker, "begin")) {
			continue
		}
		for j := i + 1; j < len(lines); j++ {
			if isMarkerLine(lines[j], markerToken(marker, "end")) {
				return i, j, true, true
			}
		}
		return i, 0, true, false
	}
	return 0, 0, false, false
}

// HasMarkerRegion reports whether original carries a complete named begin/end
// marker pair. A caller uses it to reject a corrupt bootstrap source before it
// is copied into a missing target.
func HasMarkerRegion(original []byte, marker string) bool {
	_, _, found, closed := markerBounds(strings.Split(string(original), "\n"), marker)
	return found && closed
}

// ReplaceMarker rewrites the content of a marker region with snippet.
//
// Unlike PatchMarker it neither appends nor records a sentinel: the region is
// owned and rewritten wholesale, which is how a capability sets a value the
// base scaffold cannot know in advance (for example the go directive). The
// begin and end marker lines are preserved, so repeated applications are
// idempotent and every byte outside the region is untouched.
func ReplaceMarker(original []byte, marker string, snippet []byte) ([]byte, error) {
	lines := strings.Split(string(original), "\n")
	begin, end, found, closed := markerBounds(lines, marker)
	if !found {
		return nil, fmt.Errorf("extension point %q not found", markerToken(marker, "begin"))
	}
	if !closed {
		return nil, fmt.Errorf("extension point %q is not closed", markerToken(marker, "begin"))
	}
	inserted := strings.Split(strings.TrimRight(string(snippet), "\n"), "\n")
	merged := make([]string, 0, len(lines)-(end-begin-1)+len(inserted))
	merged = append(merged, lines[:begin+1]...)
	merged = append(merged, inserted...)
	merged = append(merged, lines[end:]...)
	return []byte(strings.Join(merged, "\n")), nil
}

// PatchMarker inserts snippet into the named extension point of original.
//
// An extension point is a begin/end marker pair placed by the capability that
// owns the file. capability is the capability applying the patch; its sentinel
// (weld:<capability>:installed) makes repeated applications no-ops and lets
// several capabilities append to one region without shadowing each other. The
// snippet is appended to whatever the region already holds, and every byte
// outside the region is left untouched, so user edits in the same file survive.
func PatchMarker(original []byte, marker, capability string, snippet []byte) ([]byte, bool, error) {
	lines := strings.Split(string(original), "\n")
	begin, end, found, closed := markerBounds(lines, marker)
	if !found {
		return nil, false, fmt.Errorf("extension point %q not found", markerToken(marker, "begin"))
	}
	if !closed {
		return nil, false, fmt.Errorf("extension point %q is not closed", markerToken(marker, "begin"))
	}
	region := strings.Join(lines[begin+1:end], "\n")
	if strings.Contains(region, markerToken(capability, "installed")) {
		return original, true, nil
	}
	inserted := strings.Split(strings.TrimRight(string(snippet), "\n"), "\n")
	merged := make([]string, 0, len(lines)+len(inserted))
	merged = append(merged, lines[:end]...)
	merged = append(merged, inserted...)
	merged = append(merged, lines[end:]...)
	return []byte(strings.Join(merged, "\n")), false, nil
}
