//go:build darwin || linux || freebsd || openbsd || netbsd || dragonfly

package project

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// Lock acquires a nonblocking advisory lock on the project directory itself.
// Unlike weld.json its inode survives atomic manifest replacement. Closing
// the handle (including on process exit) releases the lock.
func Lock(root string) (func() error, error) {
	dir, err := os.Open(root)
	if err != nil {
		return nil, fmt.Errorf("open project for locking: %w", err)
	}
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		dir.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, &ConflictError{Path: root, Reason: "project locked by another weld command; retry when it finishes"}
		}
		return nil, fmt.Errorf("lock project: %w", err)
	}
	return dir.Close, nil
}
