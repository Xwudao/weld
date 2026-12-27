package scaffold

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/Xwudao/weld/internal/project"
	"github.com/Xwudao/weld/internal/template"
)

// pageNamePattern matches a canonical page-group name: a valid lower-case Go
// package name, the /<name> URL segment and the web/src/pages/<Title> directory.
var pageNamePattern = regexp.MustCompile(`^[a-z][a-z0-9]*$`)

// reservedPageNames are the built-in path segments a page group may not claim,
// whether or not a capability is installed, so adding a capability later can
// never collide with a page already on disk.
var reservedPageNames = map[string]string{
	"api":    "the API namespace is reserved for business modules",
	"assets": "the static asset directory is reserved by the frontend build",
	"route":  "route is the generated TypeScript URL helper",
}

// ValidatePageName reports why a page-group name is unusable. A usable name is a
// canonical Go package name and a safe URL segment, is not a Go keyword, and is
// not one of the reserved path segments.
func ValidatePageName(name string) error {
	if !pageNamePattern.MatchString(name) {
		return fmt.Errorf("invalid page name %q: use lowercase letters and digits starting with a letter (a valid Go package name and URL segment)", name)
	}
	if token.IsKeyword(name) {
		return fmt.Errorf("invalid page name %q: it is a Go keyword", name)
	}
	if reason, reserved := reservedPageNames[name]; reserved {
		return fmt.Errorf("invalid page name %q: %s", name, reason)
	}
	return nil
}

// PageRequirementError reports that `weld add page` needs the inertia capability,
// which is not installed. Unlike a capability's requirement chain it names the
// page request so the failure says what the user actually ran.
type PageRequirementError struct{ Name string }

func (e *PageRequirementError) Error() string {
	return fmt.Sprintf("page %q requires capability \"inertia\"; run: weld add inertia --with-dependencies, then re-run this command (or add --with-dependencies)", e.Name)
}

// PageDir is the project-relative Go package directory of a page group.
func PageDir(name string) string {
	return filepath.ToSlash(filepath.Join("internal", "pages", name))
}

// PageComponentDir is the project-relative React directory of a page group. The
// directory is the page name's exported form (articles -> Articles) so the
// default Inertia component Articles/Index resolves to
// web/src/pages/Articles/Index.tsx.
func PageComponentDir(name string) string {
	return filepath.ToSlash(filepath.Join("web", "src", "pages", template.ExportName(name)))
}

// AddPage plans installing an Inertia page group named name: an internal/pages
// package with a Page type, a NewPage constructor the Loom graph injects and a
// Register(*httpx.Router) method, plus the default React component
// web/src/pages/<Title>/Index.tsx for the route /<name>.
//
// It requires the inertia capability. A missing inertia is an error by default;
// Request.WithDependencies installs its requirement chain in the same plan (and
// still fails on the frontend exclusive group when web is installed). The page
// files are written once under page:<name> with the seam role, so a later
// upgrade or capability add never rewrites them.
//
// With req.Adopt it registers an existing hand-written package instead: nothing
// is written, the package must declare the page contract (see CheckPageContract),
// and the page is recorded and mounted exactly like a generated one.
func AddPage(req Request, name string) (*Result, error) {
	if err := ValidatePageName(name); err != nil {
		return nil, err
	}
	if req.PageCRUD && (name == "home" || req.Adopt) {
		return nil, fmt.Errorf("--crud cannot be used with --adopt or the built-in home page")
	}
	manifest, err := project.Load(req.Dir)
	if err != nil {
		return nil, err
	}

	result := &Result{Dir: req.Dir}
	if manifest.HasPage(name) {
		for _, page := range manifest.Pages {
			if page.Name == name && req.PageCRUD && !page.CRUD {
				return nil, fmt.Errorf("page %q already exists; --crud cannot overwrite its handlers", name)
			}
		}
		result.Notes = alreadyInstalledPageNotes(req.Dir, manifest, name)
		return result, nil
	}

	pageTemplate, err := template.LoadPages()
	if err != nil {
		return nil, err
	}
	pageDir := filepath.Join(req.Dir, PageDir(name))
	componentDir := filepath.Join(req.Dir, PageComponentDir(name))
	if req.Adopt {
		if err := CheckPageContract(pageDir, name); err != nil {
			return nil, err
		}
	} else {
		if hasGoFiles(pageDir) {
			return nil, &project.ConflictError{
				Path:   PageDir(name),
				Reason: fmt.Sprintf("a hand-written package already exists; register it with `weld add page %s --adopt`", name),
			}
		}
		if dirHasFiles(componentDir) {
			return nil, &project.ConflictError{
				Path:   PageComponentDir(name),
				Reason: fmt.Sprintf("a React page directory already exists; move %s aside, or register the Go package with `weld add page %s --adopt`", PageComponentDir(name), name),
			}
		}
	}
	if !manifest.HasCapability("inertia") && !req.WithDependencies {
		return nil, &PageRequirementError{Name: name}
	}

	p := newPlanner(req, manifest, result)
	if !p.present["inertia"] {
		inertiaCapability, err := req.Catalog.Get("inertia")
		if err != nil {
			return nil, err
		}
		order, err := requiredCapabilities(req.Catalog, manifest, inertiaCapability)
		if err != nil {
			return nil, err
		}
		for _, capability := range order {
			result.Notes = append(result.Notes, fmt.Sprintf("installing required capability %q", capability.Name))
			if err := p.installCapability(capability); err != nil {
				return nil, err
			}
		}
	}

	// Dependencies can ship the requested group (notably inertia's home).
	if manifest.HasPage(name) {
		if err := p.finish(); err != nil {
			return nil, err
		}
		return result, nil
	}

	capability := "page:" + name
	vars := template.Vars{
		Name:     manifest.Name,
		Module:   manifest.Module,
		Version:  pageTemplate.Version,
		Mod:      name,
		ModTitle: template.ExportName(name),
	}
	files := pageTemplate.Files
	if req.PageCRUD {
		files = pageTemplate.CRUD
		result.Notes = append(result.Notes, "CRUD example uses temporary in-memory records; replace the store and add authorization before production")
	}
	for _, file := range files {
		if req.Adopt {
			break
		}
		content, err := pageTemplate.ReadFile(file)
		if err != nil {
			return nil, err
		}
		path := string(template.Render([]byte(file.Path), vars))
		rendered := template.Render(content, vars)
		if err := p.planNewFile(path, capability, "", project.RoleSeam, rendered); err != nil {
			return nil, err
		}
	}
	if req.Adopt {
		result.Notes = append(result.Notes, fmt.Sprintf("page %q adopted: Go package %s", name, PageDir(name)))
		if info, err := os.Stat(filepath.Join(componentDir, "Index.tsx")); err != nil || !info.Mode().IsRegular() {
			result.Notes = append(result.Notes, fmt.Sprintf("warning: no %s/Index.tsx; check your custom component mapping", PageComponentDir(name)))
		}
	}

	manifest.AddPage(project.PageRef{Name: name, Version: pageTemplate.Version, CRUD: req.PageCRUD})
	if err := p.finish(); err != nil {
		return nil, err
	}
	return result, nil
}

// alreadyInstalledPageNotes explains a repeated `weld add page <name>` and
// reports managed files the user changed since install.
func alreadyInstalledPageNotes(root string, manifest *project.Manifest, name string) []string {
	notes := []string{fmt.Sprintf("page %s %s is already installed", name, manifest.PageVersion(name))}
	drift := manifest.Drift(root)
	if len(drift) == 0 {
		return notes
	}
	notes = append(notes, fmt.Sprintf("%d managed file(s) changed since install:", len(drift)))
	for _, item := range drift {
		notes = append(notes, fmt.Sprintf("  %s (%s)", item.Path, item.Reason))
	}
	return notes
}

// CheckPageContract reports why the package in dir cannot be wired as a page
// group: it is missing, has no Go files, does not parse, declares another
// package name, or lacks the declarations the generated graph references (the
// Page type, NewPage and the Register method). Handler signatures are checked by
// the Loom generation and build that follow an add.
func CheckPageContract(dir, name string) error {
	rel := filepath.ToSlash(dir)
	if name == "" {
		name = filepath.Base(dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("adopt page: %s does not exist", rel)
		}
		return err
	}
	fset := token.NewFileSet()
	declared := map[string]bool{}
	files := 0
	for _, entry := range entries {
		fileName := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(fileName, ".go") || strings.HasSuffix(fileName, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(dir, fileName), nil, parser.SkipObjectResolution)
		if err != nil {
			return fmt.Errorf("adopt page: %w", err)
		}
		files++
		if file.Name.Name != name {
			return fmt.Errorf("adopt page: %s declares package %q, want %q (the directory name)", rel, file.Name.Name, name)
		}
		for _, decl := range file.Decls {
			switch decl := decl.(type) {
			case *ast.FuncDecl:
				if decl.Recv == nil && decl.Name.Name == "NewPage" {
					results := decl.Type.Results
					if results != nil && (results.NumFields() == 1 || results.NumFields() == 2) {
						ptr, ok := results.List[0].Type.(*ast.StarExpr)
						if ok {
							id, ok := ptr.X.(*ast.Ident)
							declared["NewPage"] = ok && id.Name == "Page"
							if results.NumFields() == 2 {
								last, ok := results.List[len(results.List)-1].Type.(*ast.Ident)
								declared["NewPage"] = declared["NewPage"] && ok && last.Name == "error"
							}
						}
					}
				}
				if decl.Name.Name == "Register" && receiverTypeName(decl) == "Page" &&
					decl.Type.Params.NumFields() == 1 && decl.Type.Results.NumFields() == 0 {
					if ptr, ok := decl.Type.Params.List[0].Type.(*ast.StarExpr); ok {
						sel, ok := ptr.X.(*ast.SelectorExpr)
						declared["Register"] = ok && sel.Sel.Name == "Router"
					}
				}
			case *ast.GenDecl:
				for _, spec := range decl.Specs {
					if typ, ok := spec.(*ast.TypeSpec); ok && typ.Name.Name == "Page" {
						declared["Page"] = true
					}
				}
			}
		}
	}
	if files == 0 {
		return fmt.Errorf("adopt page: %s has no Go files", rel)
	}
	var missing []string
	for _, required := range []string{"Page", "NewPage", "Register"} {
		if !declared[required] {
			missing = append(missing, required)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("adopt page: %s does not declare %s; a page needs type Page, NewPage(*inertiaapp.App) *Page and a Register(*httpx.Router) method on Page", rel, strings.Join(missing, ", "))
	}
	return nil
}

// receiverTypeName returns the bare type name of a method receiver.
func receiverTypeName(decl *ast.FuncDecl) string {
	if decl.Recv == nil || len(decl.Recv.List) == 0 {
		return ""
	}
	expr := decl.Recv.List[0].Type
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	if ident, ok := expr.(*ast.Ident); ok {
		return ident.Name
	}
	return ""
}

// UnregisteredPages lists the packages under internal/pages that weld.json does
// not record as page groups, sorted. They are not mounted by the generated graph.
func UnregisteredPages(root string, manifest *project.Manifest) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(root, "internal", "pages"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() && !manifest.HasPage(entry.Name()) && hasGoFiles(filepath.Join(root, "internal", "pages", entry.Name())) {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

// dirHasFiles reports whether dir exists and directly holds a non-directory file.
func dirHasFiles(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			return true
		}
	}
	return false
}
