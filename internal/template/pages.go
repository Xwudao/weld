package template

import (
	"encoding/json"
	"fmt"
	"io/fs"

	weldtemplate "github.com/Xwudao/weld/internal/weldtemplate"
)

// PageTemplate is the payload `weld add page <name>` writes.
//
// A page is per-name like a business module: the same payload is rendered once
// per page group, substituting the page name into the target paths and the
// package. It is not a capability: every installed page is recorded in weld.json's
// pages list and mounted by the regenerated Loom graph, so no capability is
// created per page.
type PageTemplate struct {
	Version string       `json:"version"`
	Files   []ModuleFile `json:"files"`
	CRUD    []ModuleFile `json:"crud"`

	fsys fs.FS
}

// LoadPages returns the page payload embedded in the weldtemplate package.
func LoadPages() (*PageTemplate, error) {
	root := weldtemplate.FS()
	raw, err := fs.ReadFile(root, "pages/page.json")
	if err != nil {
		return nil, fmt.Errorf("page template: read descriptor: %w", err)
	}
	page := &PageTemplate{}
	if err := json.Unmarshal(raw, page); err != nil {
		return nil, fmt.Errorf("page template: invalid descriptor: %w", err)
	}
	if page.Version == "" {
		return nil, fmt.Errorf("page template: missing version")
	}
	if len(page.Files) == 0 {
		return nil, fmt.Errorf("page template: no files")
	}
	sub, err := fs.Sub(root, "pages")
	if err != nil {
		return nil, fmt.Errorf("page template: %w", err)
	}
	page.fsys = sub
	for _, file := range append(page.Files, page.CRUD...) {
		if file.Path == "" || file.Source == "" {
			return nil, fmt.Errorf("page template: file entry needs path and source")
		}
		if _, err := fs.Stat(page.fsys, file.Source); err != nil {
			return nil, fmt.Errorf("page template: payload %q: %w", file.Source, err)
		}
	}
	return page, nil
}

// ReadFile returns the raw payload for a page file.
func (p *PageTemplate) ReadFile(file ModuleFile) ([]byte, error) {
	raw, err := fs.ReadFile(p.fsys, file.Source)
	if err != nil {
		return nil, fmt.Errorf("page template: read %s: %w", file.Source, err)
	}
	return raw, nil
}
