package weldtemplate

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Xwudao/weld/internal/semver"
)

// TestTemplateVersions compares the embedded tree with an exported base revision.
// Ordinary unit tests need neither a Git checkout nor access to the network.
func TestTemplateVersions(t *testing.T) {
	root := os.Getenv("WELD_TEMPLATE_BASE")
	if root == "" {
		t.Skip("set WELD_TEMPLATE_BASE to the previous internal/weldtemplate tree")
	}
	base := os.DirFS(root)
	caps, err := fs.Glob(base, "capabilities/*/capability.json")
	if err != nil || len(caps) == 0 {
		t.Fatalf("no baseline capabilities under %s: %v", root, err)
	}
	for _, name := range append(caps, "modules/module.json", "commands/command.json", "crud/crud.json", "pages/page.json") {
		t.Run(name, func(t *testing.T) {
			if err := checkRelease(base, FS(), name); err != nil {
				t.Fatal(err)
			}
		})
	}
}

type release struct {
	Version string
	Changes []struct{ Version, Summary string }
	fields  map[string]any
	files   map[string]string
}

func readRelease(tree fs.FS, name string) (release, error) {
	var r release
	data, err := fs.ReadFile(tree, name)
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return r, err
	}
	if err := json.Unmarshal(data, &r.fields); err != nil {
		return r, err
	}
	// Documentation and JSON formatting alone don't change generated projects.
	for _, key := range []string{"version", "changes", "summary"} {
		delete(r.fields, key)
	}
	r.files = make(map[string]string)
	err = fs.WalkDir(tree, path.Join(path.Dir(name), "files"), func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := fs.ReadFile(tree, file)
		r.files[file] = string(body)
		return err
	})
	return r, err
}

func checkRelease(base, current fs.FS, name string) error {
	old, err := readRelease(base, name)
	if errors.Is(err, fs.ErrNotExist) {
		next, readErr := readRelease(current, name)
		if readErr != nil {
			return fmt.Errorf("read current release: %w", readErr)
		}
		if strings.TrimSpace(next.Version) == "" {
			return fmt.Errorf("%s is new and has no version", name)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("read baseline: %w", err)
	}
	next, err := readRelease(current, name)
	if err != nil {
		return fmt.Errorf("read current release: %w", err)
	}
	order, err := semver.Compare(next.Version, old.Version)
	if err != nil {
		return err
	}
	if order == 0 && maps.Equal(old.files, next.files) && reflect.DeepEqual(old.fields, next.fields) {
		return nil
	}
	if order <= 0 {
		return fmt.Errorf("bump version above %s (got %s)", old.Version, next.Version)
	}
	if path.Base(name) == "capability.json" {
		for _, change := range next.Changes {
			if change.Version == next.Version && strings.TrimSpace(change.Summary) != "" {
				return nil
			}
		}
		return fmt.Errorf("add a changes entry with a summary for %s", next.Version)
	}
	return nil
}

func TestCheckReleaseAllowsANewDescriptor(t *testing.T) {
	const name = "capability.json"
	current := fstest.MapFS{name: {Data: []byte(`{"version":"0.1.0"}`)}, "files/a": {Data: []byte("body")}}
	if err := checkRelease(fstest.MapFS{}, current, name); err != nil {
		t.Fatalf("new descriptor rejected: %v", err)
	}
	missingVersion := fstest.MapFS{name: {Data: []byte(`{}`)}, "files/a": {Data: []byte("body")}}
	if err := checkRelease(fstest.MapFS{}, missingVersion, name); err == nil || !strings.Contains(err.Error(), "no version") {
		t.Fatalf("missing version error = %v", err)
	}
}

func TestCheckRelease(t *testing.T) {
	const name = "capability.json"
	tree := func(desc, file, body string) fs.FS {
		return fstest.MapFS{name: {Data: []byte(desc)}, "files/" + file: {Data: []byte(body)}}
	}
	const v1 = `{"version":"1.9"}`
	base := tree(v1, "a", "old")
	for _, tc := range []struct {
		label, desc, file, body, want string
	}{
		{"docs", `{"summary":"updated", "version":"1.9"}`, "a", "old", ""},
		{"edited", v1, "a", "new", "bump version"},
		{"renamed", v1, "b", "old", "bump version"},
		{"requires", `{"version":"1.9","requires":["db"]}`, "a", "old", "bump version"},
		{"downgrade", `{"version":"1.8"}`, "a", "old", "bump version"},
		{"missing notes", `{"version":"1.10"}`, "a", "new", "changes entry"},
		{"release", `{"version":"1.10","changes":[{"version":"1.10","summary":"updated"}]}`, "a", "new", ""},
	} {
		t.Run(tc.label, func(t *testing.T) {
			err := checkRelease(base, tree(tc.desc, tc.file, tc.body), name)
			if (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}
