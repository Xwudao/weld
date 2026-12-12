//go:build !darwin && !linux && !freebsd && !openbsd && !netbsd && !dragonfly

package project

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Lock reserves a directory on platforms without directory flock. Never
// reclaim a stale lock automatically: its owner may still be running.
func Lock(root string) (func() error, error) {
	name := filepath.Join(root, ".weld-write.lock")
	if err := os.Mkdir(name, 0o755); err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil, &ConflictError{Path: name, Reason: "project locked; remove the lock only if no writer is running"}
		}
		return nil, fmt.Errorf("lock project: %w", err)
	}
	return func() error { return os.Remove(name) }, nil
}
