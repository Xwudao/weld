package project

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

// Transaction holds a single in-memory backup across file writes, code
// generation and checks. It is best effort, not a durable crash journal.
type Transaction struct {
	root       string
	operations []Operation
	before     *Snapshot
	touched    map[string]bool
	// createdDirs records directories this transaction created, so a rollback
	// can remove them once the files they held are restored or deleted. A
	// rolled-back plan must not leave empty package directories behind.
	createdDirs []string
}

// Begin validates the plan against the same bytes that rollback would restore.
// Extra paths cover potential tool outputs, not necessarily written by this run.
func Begin(root string, operations []Operation, extra []string) (*Transaction, error) {
	paths := slices.Clone(extra)
	for _, op := range operations {
		paths = append(paths, op.Path)
	}
	before, err := TakeSnapshot(root, paths)
	if err != nil {
		return nil, err
	}
	for _, op := range operations {
		state := before.states[op.Path]
		var readErr error
		if !state.existed {
			readErr = os.ErrNotExist
		}
		if err := op.check(state.content, readErr); err != nil {
			return nil, err
		}
	}
	return &Transaction{root: root, operations: operations, before: before, touched: map[string]bool{}}, nil
}

// Changed reports drift from the pre-check snapshot for a declared path.
func (tx *Transaction) Changed(path string) bool {
	state := tx.before.states[path]
	current, err := os.ReadFile(filepath.Join(tx.root, path))
	if errors.Is(err, os.ErrNotExist) {
		return state.existed
	}
	return err != nil || !state.existed || !bytes.Equal(current, state.content)
}

// Track includes declared tool outputs in rollback once their step starts.
func (tx *Transaction) Track(paths ...string) {
	for _, path := range paths {
		tx.touched[path] = true
	}
}

// Write rechecks each input immediately before mutation. A failed check never
// marks that input for rollback: it may now belong to a concurrent editor.
func (tx *Transaction) Write() error {
	for _, op := range tx.operations {
		file := filepath.Join(tx.root, op.Path)
		if err := op.check(os.ReadFile(file)); err != nil {
			return err
		}
		if op.Delete {
			if err := os.Remove(file); errors.Is(err, os.ErrNotExist) {
				continue
			} else if err != nil {
				return err
			}
		} else {
			if err := tx.ensureDir(filepath.Dir(file)); err != nil {
				return err
			}
			if err := WriteAtomic(file, op.Content); err != nil {
				return err
			}
		}
		tx.Track(op.Path)
	}
	return nil
}

// ensureDir creates dir and its missing parents, recording the directories it
// created so a rollback can prune them.
func (tx *Transaction) ensureDir(dir string) error {
	var missing []string
	for current := dir; ; current = filepath.Dir(current) {
		if _, err := os.Stat(current); err == nil {
			break
		}
		missing = append(missing, current)
		if current == tx.root || filepath.Dir(current) == current {
			break
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tx.createdDirs = append(tx.createdDirs, missing...)
	return nil
}

// Finish keeps successful writes or restores touched files on failure. Both
// the original error and any recovery failure remain available to callers.
func (tx *Transaction) Finish(failure error) error {
	if failure == nil || len(tx.touched) == 0 {
		return failure
	}
	if err := tx.before.RestorePaths(tx.root, slices.Sorted(maps.Keys(tx.touched))); err != nil {
		return fmt.Errorf("%w (rollback also failed: %w)", failure, err)
	}
	// Remove directories this run created, deepest first; a directory that still
	// holds a pre-existing file is left in place.
	dirs := slices.Clone(tx.createdDirs)
	slices.SortFunc(dirs, func(a, b string) int {
		switch {
		case len(a) > len(b):
			return -1
		case len(a) < len(b):
			return 1
		}
		return 0
	})
	for _, dir := range dirs {
		_ = os.Remove(dir)
	}
	return fmt.Errorf("%w (changes rolled back)", failure)
}
